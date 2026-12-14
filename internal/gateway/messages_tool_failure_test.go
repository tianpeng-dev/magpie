package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The very same result can be a value or an error code (#10034).
// Read the client's block first, then inspect what each vendor receives.
func TestMessagesToolFailureTranslated(t *testing.T) {
	for _, failed := range []bool{false, true} {
		for _, image := range []bool{false, true} {
			content := `"17"`
			if image {
				content = `[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"YQ=="}}]`
			}
			body := fmt.Sprintf(`{"model":"m","max_tokens":32,"messages":[{"role":"user","content":"go"},{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"lookup","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","is_error":%t,"content":%s}]}]}`, failed, content)
			r, err := parseAnthropic([]byte(body))
			if err != nil {
				t.Fatal(err)
			}
			for _, host := range []string{"example.invalid", "cursor", "devin", "qoder", "qoder-cn"} {
				var chat struct{ Messages []map[string]any }
				if err := json.Unmarshal(buildChat(r, "m", host, false), &chat); err != nil {
					t.Fatal(err)
				}
				var seen int
				for _, m := range chat.Messages {
					if m["role"] != "tool" {
						continue
					}
					seen++
					text, _ := m["content"].(string)
					marker := failed && host != "cursor"
					if strings.HasPrefix(text, "Error: ") != marker || (image && !strings.Contains(text, "returned an image")) || (!image && strings.TrimPrefix(text, "Error: ") != "17") {
						t.Errorf("Chat %s failed=%v image=%v: %q", host, failed, image, text)
					}
					if want := failed && host == "cursor"; (want && m["is_error"] != true) || (!want && m["is_error"] != nil) {
						t.Errorf("Chat %s: unexpected flag %v", host, m["is_error"])
					}
				}
				if seen != 1 {
					t.Fatalf("Chat %s: %d results", host, seen)
				}
			}
			var resp struct {
				Input []struct {
					Type   string
					Output json.RawMessage
				}
			}
			if err := json.Unmarshal(buildResponses(r, "m", "example.invalid", false), &resp); err != nil {
				t.Fatal(err)
			}
			seen := 0
			for _, item := range resp.Input {
				if item.Type != "function_call_output" {
					continue
				}
				seen++
				if !image {
					want := `"17"`
					if failed {
						want = `"Error: 17"`
					}
					if string(item.Output) != want {
						t.Errorf("Responses: %s, want %s", item.Output, want)
					}
					continue
				}
				var parts []map[string]any
				if err := json.Unmarshal(item.Output, &parts); err != nil {
					t.Fatal(err)
				}
				if failed {
					if len(parts) != 2 || parts[0]["type"] != "input_text" || parts[0]["text"] != "Error: tool failed" {
						t.Errorf("missing error before image: %s", item.Output)
						continue
					}
					parts = parts[1:]
				}
				if len(parts) != 1 || parts[0]["type"] != "input_image" || parts[0]["image_url"] != "data:image/png;base64,YQ==" {
					t.Errorf("lost image: %s", item.Output)
				}
			}
			if seen != 1 {
				t.Fatalf("Responses: %d results", seen)
			}
		}
	}
}
