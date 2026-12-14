package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A connection that ends before any reply need not be a relay
// that refuses WebSockets (#7156). Exercise the real dial's wrapping.
func TestRelayDialBackoff(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		want   time.Duration
	}{
		{"EOF", io.EOF, 0, 10 * time.Minute},
		{"wrapped short read", fmt.Errorf("read: %w", io.ErrUnexpectedEOF), 0, 10 * time.Minute},
		{"timeout", context.DeadlineExceeded, 0, 6 * time.Hour},
		{"unrelated error", errors.New("not an EOF"), 0, 6 * time.Hour},
		{"path not supported", nil, 404, 6 * time.Hour},
		{"rate limit", nil, 429, 10 * time.Minute},
		{"temporary failure", nil, 503, 10 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socketOn(t)
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1/v1/responses", nil)
			transport := codexSocket{next: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if tc.err != nil {
					return nil, tc.err
				}
				return &http.Response{StatusCode: tc.status, Status: http.StatusText(tc.status), Header: make(http.Header), Body: http.NoBody, Request: r}, nil
			})}
			start := time.Now()
			_, err := transport.socket(req, nil, "", nil, true, true, false)
			if !errors.Is(err, errCodexSocketFallBack) {
				t.Fatalf("dial: %v, want HTTP fallback", err)
			}
			codexShunMu.Lock()
			until := codexShun[req.URL.Host]
			codexShunMu.Unlock()
			if until.Before(start.Add(tc.want)) || until.After(time.Now().Add(tc.want)) {
				t.Fatalf("HTTP backoff %v, want %v", until.Sub(start), tc.want)
			}
		})
	}
}
