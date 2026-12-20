package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

const ccGroupRefusal = `{"error":{"message":"The provider rejected this request (type: invalid_request_error)."}}`

func TestCommandCodeGroup(t *testing.T) {
	for _, tc := range []struct {
		name string
		want int
		next int
	}{
		{"chat", 200, 1},
		{"stream", 200, 1},
		{"messages", 200, 1},
		{"second refusal", 400, 1},
		{"second busy", 503, 1},
		{"not Command Code", 400, 0},
		{"other model same vendor", 400, 0},
		{"direct", 400, 0},
		{"pass 400", 400, 0},
		{"named parameter", 400, 0},
		{"bad role", 400, 0},
		{"compaction", 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			body := ccGroupRefusal
			if tc.name == "bad role" {
				body = `{"error":{"type":"invalid_request_error","message":"Invalid role at messages.1.role"}}`
			}
			if tc.name == "named parameter" {
				body = strings.Replace(body, `"message"`, `"param":"input","message"`, 1)
			}
			a := &scripted{replies: []reply{{400, "", body}}}
			up := httptest.NewServer(a)
			t.Cleanup(up.Close)
			p := provider.Provider{ID: "first", Name: "First", Preset: "commandcode", Key: "k", Chat: up.URL + "/v1", Models: []string{"m", "m2"}}
			if tc.name == "not Command Code" {
				p.Preset = ""
			}
			if tc.name == "pass 400" {
				p.PassCodes = "400"
			}
			answer := reply{200, "", chatOK}
			path, prompt := "/v1/chat/completions", `"hi"`
			if tc.name == "messages" || tc.name == "compaction" {
				path = "/v1/messages"
				p.Chat, p.Anthropic = "", up.URL
				if tc.name == "compaction" {
					ask, _ := json.Marshal(ccCompactAsk)
					prompt = string(ask)
				}
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			switch tc.name {
			case "second refusal":
				answer = reply{400, "", ccGroupRefusal}
			case "second busy":
				answer = reply{503, "", `{"error":{"message":"temporarily unavailable"}}`}
			case "stream":
				answer = reply{200, "text/event-stream", chatStreamOK}
			}
			b := &scripted{replies: []reply{answer}}
			c := &scripted{replies: []reply{{200, "", chatOK}}}
			scriptedOn(t, "b", provider.Chat, b)
			scriptedOn(t, "c", provider.Chat, c)
			members := []string{"first/m", "first/m2", "b/m", "c/m"}
			if tc.name == "other model same vendor" {
				members = members[:2]
			}
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: members, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			model := "group/g"
			if tc.name == "direct" {
				model = "first/m"
			}
			req := `{"model":"` + model + `","max_tokens":50,"messages":[{"role":"user","content":` + prompt + `}]}`
			if tc.name == "stream" {
				req = strings.Replace(req, `"max_tokens"`, `"stream":true,"max_tokens"`, 1)
			}
			r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(req))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s := New()
			s.Handler().ServeHTTP(w, r)
			t.Logf("status=%d calls=%d/%d/%d", w.Code, a.n, b.n, c.n)
			if w.Code != tc.want || a.n != 1 || b.n != tc.next || c.n != 0 {
				t.Fatalf("unexpected dispatch: %s", w.Body.String())
			}
			if tc.want == 200 && !strings.Contains(w.Body.String(), "hello") && !strings.Contains(w.Body.String(), "from b") {
				t.Fatal("missing answer from b")
			}
			route := s.trace.routes[len(s.trace.routes)-1]
			if len(route.Tries) != 1+tc.next || route.Tries[0].Rest != nil {
				t.Fatalf("unexpected attempts or rest: %+v", route.Tries)
			}
			if tc.name == "compaction" && route.Kind != KindCompact {
				t.Fatal("fixture did not trigger compaction")
			}
		})
	}
}
