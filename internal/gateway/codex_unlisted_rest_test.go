package gateway

import (
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// #6317: a Codex member that none of the accounts lists is still tried.
// Once the backend agrees with the list, a working fallback should not
// pay for the same refusal again a minute later.
func TestCodexUnlistedRest(t *testing.T) {
	const user = "one@example.com"
	const model = "gpt-5.3-codex"
	const denied = `{"detail":"The 'gpt-5.3-codex' model is not supported when using Codex with a ChatGPT account."}`
	for _, tc := range []struct {
		name, listed, body string
		cap                int
		want               time.Duration
	}{
		{"absent", "another", denied, 0, longestRetry},
		{"short cap", "another", denied, 3, 3 * time.Minute},
		{"long cap", "another", denied, 60, longestRetry},
		{"listed", model, denied, 0, fallbackCooldown},
		{"unknown", "", denied, 0, fallbackCooldown},
		{"other model named", "another", `{"detail":"The 'different' model is not supported when using Codex with a ChatGPT account."}`, 0, fallbackCooldown},
		{"different 400", "another", `{"detail":"Model not supported for this endpoint"}`, 0, fallbackCooldown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			list := func(id string) {
				t.Helper()
				if err := catalog.SaveLive("codex@"+provider.KeyID(user), provider.CodexBase, []catalog.Model{{ID: id}}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.listed != "" {
				list(tc.listed)
			}
			c := candidate{p: provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: user}, RestCap: tc.cap}, model: model}
			other := candidate{p: provider.Provider{ID: "spare"}, rest: "spare", model: "other"}
			before := time.Now().Round(0)
			r := New().restAfter(c, http.StatusBadRequest, nil, []byte(tc.body))
			after := time.Now().Round(0)
			if r.Until.Before(before.Add(tc.want)) || r.Until.After(after.Add(tc.want)) {
				t.Fatalf("rest %v, want %v", r.Until.Sub(before), tc.want)
			}
			if r.Key != c.restID() || r.Model != model || r.Failures != 1 {
				t.Fatalf("model rest: %+v", r)
			}
			if _, ok := restOf(c.restKey()); ok {
				t.Fatal("rested the account")
			}
			order := func() string {
				out, _ := restLast([]candidate{c, other}, planned{order: make([]Weighed, 2)})
				return out[0].p.ID
			}
			if order() != "spare" {
				t.Fatal("did not prefer the ready fallback")
			}
			if tc.name != "absent" {
				return
			}
			if len(probeOne([]candidate{c})) != 1 {
				t.Fatal("lost the only candidate")
			}
			sibling := c
			sibling.model = "another"
			if _, ok := restingOf(sibling); ok {
				t.Fatal("sibling model rested")
			}
			peer := c
			peer.p.Account = &provider.Account{Agent: "codex", User: "two@example.com"}
			if _, ok := restingOf(peer); ok {
				t.Fatal("another account rested")
			}
			list(model)
			if order() != "codex" {
				t.Fatal("still resting after the account listed the model")
			}
			if _, ok := restOf(c.restID()); ok {
				t.Fatal("stale rest left behind")
			}
		})
	}
}
