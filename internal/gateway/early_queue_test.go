package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// With a watched account the key's slot is taken before the first try.
// If another account answers, that wait still belongs to the queue.
func TestSentKeepsQueueBeforeFirstTry(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t)
	b.fails["acct-1"] = http.StatusBadGateway
	capUsage(t, map[string]float64{"me@example.com": 20, "spare@example.com": 20})
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountCap("codex", "me@example.com", 90); err != nil {
		t.Fatal(err)
	}
	s := New()
	key := access.Identity{KeyID: "team", MaxConcurrency: 1}
	release, _, err := s.keyLanes.take(t.Context(), keyLane(key.KeyID), 1, 0, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(access.WithIdentity(t.Context(), key), "POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"ping"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Handler().ServeHTTP(rec, req)
	}()
	defer func() {
		release()
		<-done
	}()
	waitFor(t, "turn queued at its key", func() bool { return s.KeyLanes()[key.KeyID].Waiting == 1 })
	time.Sleep(40 * time.Millisecond)
	release()
	<-done
	if tried, _ := b.seen(); rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") || tried != "acct-1,acct-2" {
		t.Fatalf("status %d, tried %s, body %s", rec.Code, tried, rec.Body.String())
	}
	routes := s.Trace(t.Context(), 0, 0).Routes
	if len(routes) != 1 || len(routes[0].Tries) != 2 {
		t.Fatalf("want one route with two tries, got %d routes", len(routes))
	}
	r := routes[0]
	q := r.Tries[0].Queued
	if r.Tries[0].Status != 502 || r.Tries[1].Status != 200 {
		t.Fatalf("try statuses %d, %d", r.Tries[0].Status, r.Tries[1].Status)
	}
	if q <= 0 || r.Tries[1].Queued != 0 || r.Tries[0].Start.Sub(r.Time).Milliseconds() < q {
		t.Fatalf("want only the first try queued, got %d and %d ms", q, r.Tries[1].Queued)
	}
	rows := usage.Load(time.Time{})
	if len(rows) == 0 {
		t.Fatal("no usage")
	}
	u := rows[len(rows)-1]
	if u.Queued != q || r.Queued != q || u.Own != r.Own || u.Retried != r.Retried ||
		u.Own+u.Retried+u.Queued > u.Sent+1 {
		t.Fatalf("first queued %d, route queued %d, usage queued %d, own %d, retried %d, sent %d", q, r.Queued, u.Queued, u.Own, u.Retried, u.Sent)
	}
}
