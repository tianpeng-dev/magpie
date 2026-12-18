package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// No request body can cross a tunnel that the proxy never opened.
// Check the running total while CONNECT is pending as well as the final
// row, including a request answered by another member.
func TestUploadBeforeConnect(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		t.Run(fmt.Sprintf("fallback=%v", fallback), func(t *testing.T) {
			fresh(t)
			s := New()
			var connects, received atomic.Int64
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodConnect || r.Host != "lab.invalid:443" {
					t.Errorf("unexpected proxy request: %s %s", r.Method, r.Host)
				}
				connects.Add(1)
				if got := s.Traffic().Up; got != 0 {
					t.Errorf("before CONNECT: counted %d body bytes", got)
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			t.Cleanup(proxy.Close)
			zero := 0
			if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: "https://lab.invalid/v1", Proxy: proxy.URL, RetryCount: &zero, Patience: provider.PatienceOff}); err != nil {
				t.Fatal(err)
			}
			model, wantCode, wantTries := "a/m", 502, 1
			if fallback {
				ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					n, err := io.Copy(io.Discard, r.Body)
					if err != nil {
						t.Error(err)
					}
					received.Add(n)
					w.Header().Set("Content-Type", "application/json")
					io.WriteString(w, chatOK)
				}))
				t.Cleanup(ok.Close)
				if err := provider.Save(provider.Provider{ID: "b", Name: "B", Key: "k", Models: []string{"m"}, Chat: ok.URL + "/v1"}); err != nil {
					t.Fatal(err)
				}
				if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
					t.Fatal(err)
				}
				model, wantCode, wantTries = "group/g", 200, 2
			}
			code, _ := postAs(t, s, "", fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":"hi"}]}`, model))
			if code != wantCode || connects.Load() != 1 || fallback && received.Load() == 0 {
				t.Fatalf("HTTP %d, CONNECTs %d, received %d", code, connects.Load(), received.Load())
			}
			route := lastRoute(s)
			if len(route.Tries) != wantTries {
				t.Fatalf("tries %d, want %d", len(route.Tries), wantTries)
			}
			row := rowOf(t, func(u usage.Record) bool { return u.RouteID == route.ID })
			if row.PlainBytes <= 0 {
				t.Error("missing uncompressed body size")
			}
			if got, want := s.Traffic().Up, received.Load(); int64(row.UpBytes) != want || got != want {
				t.Errorf("unopened tunnel: ledger=%d traffic=%d received=%d", row.UpBytes, got, want)
			}
		})
	}
}
