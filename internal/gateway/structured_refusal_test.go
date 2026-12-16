package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A Chat upstream's structured refusal — the words OpenAI's docs give it
// in delta.refusal, ended by a plain finish_reason stop — reaches a
// Messages client as the refusal's own words and a refusal end, not as an
// empty reply ended end_turn (#10035, tianpeng-dev).
func TestChatRefusalReachesAnAnthropicClient(t *testing.T) {
	out := chatToAnthropic(t,
		`{"id":"x","choices":[{"index":0,"delta":{"role":"assistant","refusal":""}}]}`,
		`{"id":"x","choices":[{"index":0,"delta":{"refusal":"Cannot "}}]}`,
		`{"id":"x","choices":[{"index":0,"delta":{"refusal":"answer this question."}}]}`,
		`{"id":"x","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`[DONE]`,
	)
	var text strings.Builder
	var stop string
	for _, ev := range out {
		switch ev["type"] {
		case "content_block_delta":
			if d, ok := ev["delta"].(map[string]any); ok && d["type"] == "text_delta" {
				text.WriteString(d["text"].(string))
			}
		case "message_delta":
			if d, ok := ev["delta"].(map[string]any); ok {
				stop, _ = d["stop_reason"].(string)
			}
		}
	}
	if text.String() != "Cannot answer this question." {
		t.Fatalf("the refusal's words never reached the client: text = %q, want %q", text.String(), "Cannot answer this question.")
	}
	if stop != "refusal" {
		t.Fatalf("the reply ended stop_reason %q, want refusal: the client can't tell a refusal from an ordinary end", stop)
	}
}

// The same reply for a client that didn't stream: the refusal's words are
// the content and the stop reason names the refusal, where the reported
// reply came back with content: [] and stop_reason end_turn.
func TestChatRefusalAnsweredWhole(t *testing.T) {
	var d chatDecoder
	var col collector
	for _, c := range []string{
		`{"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","refusal":"Cannot answer this question."}}]}`,
		`{"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
	} {
		if err := d.decode(c, col.add); err != nil {
			t.Fatal(err)
		}
	}
	out := render(provider.Anthropic, col.finish(), &Request{Model: "m"})
	var got struct {
		Content    []map[string]any `json:"content"`
		StopReason string           `json:"stop_reason"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Content) != 1 || got.Content[0]["type"] != "text" || got.Content[0]["text"] != "Cannot answer this question." {
		t.Fatalf("the refusal came back as %v, want one text block with its words:\n%s", got.Content, out)
	}
	if got.StopReason != "refusal" {
		t.Fatalf("stop_reason = %q, want refusal:\n%s", got.StopReason, out)
	}
}

// A Responses upstream's refusal, streamed as the docs' events give it,
// reaches a Messages client the same way (#10035).
func TestResponsesRefusalReachesAnAnthropicClient(t *testing.T) {
	evs := translateStream(t, provider.Responses, provider.Anthropic,
		`{"type":"response.created","response":{"id":"r1","model":"m"}}`,
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","role":"assistant","id":"msg_1","content":[]}}`,
		`{"type":"response.content_part.added","item_id":"msg_1","output_index":0,"content_index":0,"part":{"type":"refusal","refusal":""}}`,
		`{"type":"response.refusal.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"Cannot "}`,
		`{"type":"response.refusal.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"answer this question."}`,
		`{"type":"response.refusal.done","item_id":"msg_1","output_index":0,"content_index":0,"refusal":"Cannot answer this question."}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","id":"msg_1","status":"completed","content":[{"type":"refusal","refusal":"Cannot answer this question."}]}}`,
		`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[{"type":"message","role":"assistant","id":"msg_1","status":"completed","content":[{"type":"refusal","refusal":"Cannot answer this question."}]}],"usage":{"input_tokens":1,"output_tokens":2}}}`,
	)
	var text strings.Builder
	var stop string
	for _, ev := range evs {
		switch ev["type"] {
		case "content_block_delta":
			if d, ok := ev["delta"].(map[string]any); ok && d["type"] == "text_delta" {
				text.WriteString(d["text"].(string))
			}
		case "message_delta":
			if d, ok := ev["delta"].(map[string]any); ok {
				stop, _ = d["stop_reason"].(string)
			}
		}
	}
	if text.String() != "Cannot answer this question." {
		t.Fatalf("the refusal's words never reached the client: text = %q, want %q", text.String(), "Cannot answer this question.")
	}
	if stop != "refusal" {
		t.Fatalf("the reply ended stop_reason %q, want refusal", stop)
	}
}

// The same reply for a client that didn't stream.
func TestResponsesRefusalAnsweredWhole(t *testing.T) {
	out := translateWhole(t, provider.Responses, provider.Anthropic,
		`{"type":"response.created","response":{"id":"r1","model":"m"}}`,
		`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","role":"assistant","id":"msg_1","content":[]}}`,
		`{"type":"response.refusal.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":"Cannot answer this question."}`,
		`{"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","id":"msg_1","status":"completed","content":[{"type":"refusal","refusal":"Cannot answer this question."}]}}`,
		`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[{"type":"message","role":"assistant","id":"msg_1","status":"completed","content":[{"type":"refusal","refusal":"Cannot answer this question."}]}],"usage":{"input_tokens":1,"output_tokens":2}}}`,
	)
	var got struct {
		Content    []map[string]any `json:"content"`
		StopReason string           `json:"stop_reason"`
	}
	b, _ := json.Marshal(out)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Content) != 1 || got.Content[0]["type"] != "text" || got.Content[0]["text"] != "Cannot answer this question." {
		t.Fatalf("the refusal came back as %v, want one text block with its words", got.Content)
	}
	if got.StopReason != "refusal" {
		t.Fatalf("stop_reason = %q, want refusal", got.StopReason)
	}
}

// wholeBodyLines reads a vendor's whole reply as the data lines of the
// stream it stands for (streamedWhole, whole_stream.go), as a translation
// of a provider asked whole reads it.
func wholeBodyLines(t *testing.T, proto provider.Protocol, body string) []string {
	t.Helper()
	var lines []string
	for _, e := range wholeEvents(proto, []byte(body)) {
		if s, ok := e.data.(string); ok {
			lines = append(lines, s)
			continue
		}
		b, err := json.Marshal(e.data)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(b))
	}
	return lines
}

// A provider asked whole (StreamOff, wholeAsAsked) answers a refusal in
// message.refusal; its whole body goes to the decoder as the stream it
// stands for, and the refusal must survive the fabrication (#10035).
func TestChatWholeBodyRefusalKeepsItsWords(t *testing.T) {
	body := `{"id":"c1","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","refusal":"Cannot answer this question."},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`
	out := translateWhole(t, provider.Chat, provider.Anthropic, wholeBodyLines(t, provider.Chat, body)...)
	var got struct {
		Content    []map[string]any `json:"content"`
		StopReason string           `json:"stop_reason"`
	}
	b, _ := json.Marshal(out)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Content) != 1 || got.Content[0]["type"] != "text" || got.Content[0]["text"] != "Cannot answer this question." {
		t.Fatalf("the refusal came back as %v, want one text block with its words", got.Content)
	}
	if got.StopReason != "refusal" {
		t.Fatalf("stop_reason = %q, want refusal", got.StopReason)
	}
}

// The same for a Responses body whose message carries a refusal part.
func TestResponsesWholeBodyRefusalKeepsItsWords(t *testing.T) {
	body := `{"id":"r1","object":"response","status":"completed","model":"m","output":[{"type":"message","role":"assistant","id":"msg_1","status":"completed","content":[{"type":"refusal","refusal":"Cannot answer this question."}]}],"usage":{"input_tokens":1,"output_tokens":2}}`
	out := translateWhole(t, provider.Responses, provider.Anthropic, wholeBodyLines(t, provider.Responses, body)...)
	var got struct {
		Content    []map[string]any `json:"content"`
		StopReason string           `json:"stop_reason"`
	}
	b, _ := json.Marshal(out)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Content) != 1 || got.Content[0]["type"] != "text" || got.Content[0]["text"] != "Cannot answer this question." {
		t.Fatalf("the refusal came back as %v, want one text block with its words", got.Content)
	}
	if got.StopReason != "refusal" {
		t.Fatalf("stop_reason = %q, want refusal", got.StopReason)
	}
}

// A refusal can be reported at several levels. Each part reaches the
// client once even when only the final snapshot carries its words.
func TestResponsesRefusalByPart(t *testing.T) {
	const first = `{"type":"response.refusal.delta","output_index":0,"item_id":"m","content_index":0,"delta":"A"}`
	const done = `{"type":"response.refusal.done","output_index":0,"item_id":"m","content_index":0,"refusal":"A"}`
	const next = `{"type":"response.refusal.done","output_index":0,"item_id":"m","content_index":1,"refusal":"B"}`
	const part = `{"type":"response.content_part.done","output_index":0,"item_id":"m","content_index":1,"part":{"type":"refusal","refusal":"B"}}`
	const item = `{"type":"message","role":"assistant","id":"m","content":[{"type":"refusal","refusal":"A"},{"type":"refusal","refusal":"B"}]}`
	const itemDone = `{"type":"response.output_item.done","output_index":0,"item":` + item + `}`
	const end = `{"type":"response.completed","response":{"status":"completed","output":[]}}`
	const final = `{"type":"response.completed","response":{"status":"completed","output":[` + item + `]}}`
	for name, lines := range map[string][]string{
		"separate items":  {first, `{"type":"response.refusal.done","output_index":1,"item_id":"other","content_index":0,"refusal":"B"}`, end},
		"partial delta":   {first, `{"type":"response.refusal.done","output_index":0,"item_id":"m","content_index":0,"refusal":"AB"}`, end},
		"two done":        {done, next, end},
		"delta then done": {first, done, next, end},
		"part only":       {first, part, end},
		"item only":       {itemDone, end},
		"final only":      {final},
		"every level":     {first, done, next, part, itemDone, final},
	} {
		t.Run(name, func(t *testing.T) {
			out := translateWhole(t, provider.Responses, provider.Anthropic, lines...)
			var got struct {
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
				Stop string `json:"stop_reason"`
			}
			b, _ := json.Marshal(out)
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			var text string
			for _, p := range got.Content {
				text += p.Text
			}
			if text != "AB" || got.Stop != "refusal" {
				t.Fatalf("got %q (%s), want AB (refusal)", text, got.Stop)
			}
		})
	}
}

// A refusal snapshot can fill in words without overriding an explicit
// upstream output limit. Streamed clients should receive the words once.
func TestResponsesRefusalKeepsLimit(t *testing.T) {
	events := translateStream(t, provider.Responses, provider.Anthropic,
		`{"type":"response.created","response":{"id":"r","model":"m"}}`,
		`{"type":"response.refusal.delta","output_index":0,"content_index":0,"delta":"Can"}`,
		`{"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","content":[{"type":"refusal","refusal":"Cannot"}]}]}}`)
	var text, stop string
	for _, ev := range events {
		d, _ := ev["delta"].(map[string]any)
		if s, ok := d["text"].(string); ok {
			text += s
		}
		if s, ok := d["stop_reason"].(string); ok {
			stop = s
		}
	}
	if text != "Cannot" || stop != "max_tokens" {
		t.Fatalf("got %q (%s), want Cannot (max_tokens)", text, stop)
	}
}

// Check the whole stream, including the first event and the single end
// seen by a Messages client. The final snapshot repeats both deltas.
func TestRefusalSplitWithEscapedText(t *testing.T) {
	for _, tc := range []struct {
		name     string
		api      provider.Protocol
		chunks   []string
		wantStop string
	}{
		{"chat", provider.Chat, []string{
			`{"id":"c","choices":[{"index":0,"delta":{"refusal":"无法\n"}}]}`,
			`{"id":"c","choices":[{"index":0,"delta":{"refusal":"回答 <&> \"🙂\""}}]}`,
			`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		}, "refusal"},
		{"responses", provider.Responses, []string{
			`{"type":"response.refusal.delta","item_id":"m","output_index":0,"content_index":0,"delta":"无法\n"}`,
			`{"type":"response.refusal.delta","item_id":"m","output_index":0,"content_index":0,"delta":"回答 <&> \"🙂\""}`,
			`{"type":"response.refusal.done","item_id":"m","output_index":0,"content_index":0,"refusal":"无法\n回答 <&> \"🙂\""}`,
			`{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","id":"m","role":"assistant","content":[{"type":"refusal","refusal":"无法\n回答 <&> \"🙂\""}]}]}}`,
		}, "refusal"},
		{"ordinary text", provider.Chat, []string{
			`{"id":"c","choices":[{"index":0,"delta":{"content":"无法\n"}}]}`,
			`{"id":"c","choices":[{"index":0,"delta":{"content":"回答 <&> \"🙂\""}}]}`,
			`{"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		}, "end_turn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := translateStream(t, tc.api, provider.Anthropic, tc.chunks...)
			if len(events) == 0 || events[0]["type"] != "message_start" || events[len(events)-1]["type"] != "message_stop" {
				t.Fatalf("missing start or end: %v", events)
			}
			var text, stop string
			var starts, ends, reasons int
			for _, e := range events {
				switch e["type"] {
				case "message_start":
					starts++
				case "message_stop":
					ends++
				}
				if d, ok := e["delta"].(map[string]any); ok {
					if v, ok := d["text"].(string); ok {
						text += v
					}
					if v, ok := d["stop_reason"].(string); ok {
						stop = v
						reasons++
					}
				}
			}
			if text != "无法\n回答 <&> \"🙂\"" || stop != tc.wantStop || starts != 1 || ends != 1 || reasons != 1 {
				t.Fatalf("text %q, stop %q, starts %d, ends %d, reasons %d", text, stop, starts, ends, reasons)
			}
		})
	}
}
