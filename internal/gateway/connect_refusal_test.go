package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// An HTTP proxy can answer CONNECT without ever opening the tunnel.
// A busy vendor can use the very same words after reading a POST.
func TestProxyConnectRefusal(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		status, retries, want int
	}{
		{"unavailable", 503, -1, 1 + lastRetries},
		{"authentication", 407, 0, 1},
		{"explicit", 503, 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			fastPauses(t)
			retryRulesSet(t, tc.retries, "", "")
			connects := refusingProxy(t, tc.status)
			s := New()
			code, _ := postAs(t, s, "", hiChat)
			r := lastRoute(s)
			if code != 502 || int(connects.Load()) != tc.want || len(r.Tries) != tc.want {
				t.Errorf("CONNECT refused: status %d, %d CONNECTs, %d tries, want 502 and %d", code, connects.Load(), len(r.Tries), tc.want)
			}
			for _, tr := range r.Tries {
				if tr.Fail != failProxy || tr.Rest != nil || proxyDown.MatchString(tr.Error) || !strings.Contains(tr.Error, http.StatusText(tc.status)) {
					t.Errorf("refused tunnel: failure %q, rest %v, error %q", tr.Fail, tr.Rest, tr.Error)
					break
				}
			}
		})
	}
}

func refusingProxy(t *testing.T, status int) *atomic.Int32 {
	t.Helper()
	var connects atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "lab.invalid:443" {
			t.Errorf("unexpected %s %s", r.Method, r.Host)
		}
		connects.Add(1)
		w.WriteHeader(status)
	}))
	t.Cleanup(proxy.Close)
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "ka", Models: []string{"m"}, Chat: "https://lab.invalid/v1", Proxy: proxy.URL}); err != nil {
		t.Fatal(err)
	}
	return &connects
}

// The other member must still answer. The first must not be put aside
// on the strength of a reply from its proxy.
func TestProxyConnectFallback(t *testing.T) {
	fresh(t)
	retryRulesSet(t, 0, "", "")
	connects := refusingProxy(t, 503)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, chatOK)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "b", Name: "B", Key: "kb", Models: []string{"m"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, _ := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	r := lastRoute(s)
	if code != 200 || connects.Load() != 1 || len(r.Tries) != 2 {
		t.Fatalf("status %d, %d CONNECTs, %d tries", code, connects.Load(), len(r.Tries))
	}
	if tr := r.Tries[0]; tr.Fail != failProxy || tr.Rest != nil {
		t.Fatalf("first member: failure %q, rest %v", tr.Fail, tr.Rest)
	}
	if n := len(rests()); n != 0 {
		t.Errorf("rested %d after a proxy refusal", n)
	}
}

func TestVendorUnavailableAfterPost(t *testing.T) {
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, -1, "", "")
	err := reply{503, "", `{"error":{"message":"Service Unavailable"}}`}
	a := &scripted{replies: []reply{err, err, err, {200, "", chatOK}}}
	loneWith(t, a, func(p *provider.Provider) { p.Patience = 0 })
	s := New()
	if code, _ := postAs(t, s, "", hiChat); code != 200 || a.n != 4 {
		t.Fatalf("vendor unavailable: status %d after %d asks", code, a.n)
	}
	if f := lastRoute(s).Tries[0].Fail; f != failOther {
		t.Errorf("vendor failure %q", f)
	}
}

func TestProxyConnectAccepted(t *testing.T) {
	for _, tr := range []*http.Transport{vendorTransport(0), uploadTransport(0)} {
		if check := tr.Clone().OnProxyConnectResponse; check != nil {
			if err := check(t.Context(), nil, nil, &http.Response{StatusCode: 200}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// The same proxy can refuse one target and serve another (#2682).
func TestProxyConnectOtherHost(t *testing.T) {
	fresh(t)
	retryRulesSet(t, 0, "", "")
	var tunnels, posts atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodConnect && r.Host == "lab.invalid:443":
			tunnels.Add(1)
			w.WriteHeader(503)
		case r.Method == http.MethodPost && r.Host == "other.invalid":
			posts.Add(1)
			io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, chatOK)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.Host)
			w.WriteHeader(400)
		}
	}))
	t.Cleanup(proxy.Close)
	for _, p := range []provider.Provider{
		{ID: "a", Name: "A", Key: "ka", Models: []string{"m"}, Chat: "https://lab.invalid/v1", Proxy: proxy.URL},
		{ID: "b", Name: "B", Key: "kb", Models: []string{"m"}, Chat: "http://other.invalid/v1", Proxy: proxy.URL},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, _ := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || tunnels.Load() != 1 || posts.Load() != 1 {
		t.Fatalf("status %d, %d CONNECTs, %d POSTs", code, tunnels.Load(), posts.Load())
	}
}
