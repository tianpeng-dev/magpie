package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A Chat upstream whose call's arguments stopped mid-JSON (the model hit
// its output limit: finish_reason length) is still an answer a /v1/messages
// turn asked whole can read: the reply keeps the call, its cut arguments
// kept under input, and says max_tokens. With the arguments kept raw, the
// reply could not be marshaled and the client was handed a 200 with no
// body at all (#10032).
func TestMessagesCutCallArgumentsAreReplyNotNothing(t *testing.T) {
	setup(t, provider.Chat, &fake{t: t, reply: sse(
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\"number\":12"}}]}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"length"}],"usage":{"prompt_tokens":5,"completion_tokens":4,"total_tokens":9}}`,
		`data: [DONE]`)})
	code, body := post(t, "/v1/messages", `{"model":"fake/m1","max_tokens":100,"stream":false,"tools":[{"name":"lookup","description":"read a number","input_schema":{"type":"object","properties":{"number":{"type":"number"}}}}],"messages":[{"role":"user","content":"give me a number"}]}`)
	if code != 200 {
		t.Fatalf("a cut call's reply: %d %s", code, body)
	}
	if body == "" {
		t.Fatal("the reply's body is empty: the client reads nothing and no stop_reason (#10032)")
	}
	var out struct {
		Stop    string `json:"stop_reason"`
		Content []struct {
			Type  string         `json:"type"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("unmarshal the reply: %v\n%s", err, body)
	}
	if out.Stop != "max_tokens" {
		t.Errorf("stop_reason %q, want max_tokens: the upstream said length\n%s", out.Stop, body)
	}
	if len(out.Content) != 1 || out.Content[0].Type != "tool_use" || out.Content[0].Name != "lookup" {
		t.Fatalf("content %v, want the cut call\n%s", out.Content, body)
	}
	if got, _ := out.Content[0].Input["input"].(string); got != `{"number":12` {
		t.Errorf("the call's input %v, want the cut arguments kept under input\n%s", out.Content[0].Input, body)
	}
}

// A streamed call's arguments are read the way a whole reply's are: whole
// JSON kept as it lies, arguments that stopped mid-JSON kept wrapped, so
// every renderer's marshal holds (#10032).
func TestStreamedCutArgumentsWrappedNotRaw(t *testing.T) {
	var c collector
	c.add(Event{Kind: KToolStart, ID: "c1", Name: "lookup"})
	c.add(Event{Kind: KToolArgs, Text: `{"number":12`})
	res := c.finish()
	if len(res.Parts) != 1 || res.Parts[0].Kind != ToolCall {
		t.Fatalf("parts %v, want the call", res.Parts)
	}
	var in map[string]any
	if err := json.Unmarshal(res.Parts[0].Args, &in); err != nil {
		t.Fatalf("the call's arguments do not read: %v (%s)", err, res.Parts[0].Args)
	}
	if got, _ := in["input"].(string); got != `{"number":12` {
		t.Errorf("input %s, want the cut arguments kept under input", res.Parts[0].Args)
	}
}

// A syntactically valid JSON value may still be an invalid tool input.
// A Messages client expects an object even for a streamed call collected
// into one reply. Preserve the value under input just as parseArgs does.
func TestCollectedToolInputIsAnObject(t *testing.T) {
	for _, s := range []string{`[]`, `null`, `"text"`, `42`, `false`, `{"n":1}`, `{"n":`, ``} {
		t.Run(s, func(t *testing.T) {
			var c collector
			c.add(Event{Kind: KToolStart, ID: "c", Name: "lookup"})
			c.add(Event{Kind: KToolArgs, Text: s})
			c.add(Event{Kind: KStop, Stop: "tool"})
			raw := render(provider.Anthropic, c.finish(), &Request{Model: "m"})
			var msg struct {
				Content []struct {
					Input json.RawMessage `json:"input"`
				} `json:"content"`
			}
			if err := json.Unmarshal(raw, &msg); err != nil || len(msg.Content) != 1 {
				t.Fatalf("invalid tool reply: %s", raw)
			}
			var in map[string]any
			if err := json.Unmarshal(msg.Content[0].Input, &in); err != nil || in == nil {
				t.Fatalf("tool input must be an object, got %s", msg.Content[0].Input)
			}
			switch s {
			case "":
				if len(in) != 0 {
					t.Fatalf("empty arguments: %v", in)
				}
			case `{"n":1}`:
				if in["n"] != float64(1) {
					t.Fatalf("valid object changed: %v", in)
				}
			default:
				if in["input"] != s {
					t.Fatalf("lost arguments: %v", in)
				}
			}
		})
	}
}

// A malformed field other than a tool's arguments can still keep a whole
// reply from rendering. The relay must report the failure before writing
// success, so the caller gets a readable error and the same status (#10032).
func TestWholeReplyRenderFailureIsAnError(t *testing.T) {
	events := make(chan Event, 2)
	events <- Event{Kind: KText, Text: "ok"}
	events <- Event{Kind: KStop, Stop: "stop", StopDetails: json.RawMessage("{")}
	close(events)
	w := httptest.NewRecorder()
	code, reason := relayStatus(w, provider.Anthropic, "test", &Request{Model: "m"}, events, &Usage{}, func() {})
	if code != http.StatusBadGateway || w.Code != code {
		t.Fatalf("unrenderable reply: returned %d, wrote %d, want 502", code, w.Code)
	}
	var reply struct {
		Type  string `json:"type"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || reply.Type != "error" || reason == "" || reply.Error.Message != reason {
		t.Fatalf("want a readable gateway error matching %q, got %s", reason, w.Body)
	}
}
