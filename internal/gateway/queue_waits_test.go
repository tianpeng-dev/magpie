package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
)

// A key can take its own slot at once and still wait on its parent.
// Canceling the wait also has to give the child's slot back (#10040).
func TestIssuerQueueWait(t *testing.T) {
	for _, cancelWait := range []bool{false, true} {
		s := &Server{}
		parent := access.Identity{KeyID: "parent", MaxConcurrency: 1}
		child := access.Identity{KeyID: "child", MaxConcurrency: 1, Issuer: &parent}
		release, _, err := s.keyLanes.take(t.Context(), keyLane(parent.KeyID), 1, 0, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		h := &keyHold{s: s, who: child, turn: make(chan struct{}, 1)}
		ctx, cancel := context.WithCancel(context.WithValue(t.Context(), keyHoldKey{}, h))
		done := make(chan error, 1)
		var issuer, total time.Duration
		go func() {
			var err error
			total, err = keySlotWait(ctx, &issuer)
			done <- err
		}()
		within(t, "child waiting on its parent", func() bool { return s.KeyLanes()["parent"].Waiting == 1 })
		time.Sleep(3 * time.Millisecond) // at least one whole recorded millisecond
		if cancelWait {
			cancel()
		} else {
			release()
		}
		err = <-done
		cancel()
		if cancelWait {
			release()
		}
		h.release()
		if (!cancelWait && err != nil) || (cancelWait && err != context.Canceled) {
			t.Fatalf("cancel=%v: %v", cancelWait, err)
		}
		if total < time.Millisecond || issuer != total {
			t.Fatalf("issuer waited %v of %v", issuer, total)
		}
		if len(s.KeyLanes()) != 0 {
			t.Fatalf("slots not returned: %v", s.KeyLanes())
		}
	}
}

func TestQueueWaitsAddUp(t *testing.T) {
	if queueWaits(0, 0, 0, 0) != nil || queueWaits(0, 0, 0, 999*time.Microsecond) != nil {
		t.Fatal("sub-millisecond total got a breakdown")
	}
	ms := time.Millisecond
	got := queueWaits(300*ms, 200*ms, 104*ms, 50*ms)
	if got == nil || *got != (QueueWaits{Key: 100, Issuer: 200, Provider: 104, RPM: 50}) {
		t.Fatalf("split: %+v", got)
	}
	for _, n := range []time.Duration{0, 1, 299, 500, 999, 1000, 12345} {
		for _, m := range []time.Duration{0, 1, 660, 800, 1000, 2345} {
			k, i, l, r := (n+m)*time.Microsecond, m*time.Microsecond, n*time.Microsecond, m*time.Microsecond
			got := queueWaits(k, i, l, r)
			want := (k + l + r).Milliseconds()
			if want == 0 && got == nil {
				continue
			}
			if got == nil || got.Key+got.Issuer+got.Provider+got.RPM != want || got.Key < 0 || got.Issuer < 0 || got.Provider < 0 || got.RPM < 0 {
				t.Fatalf("%d + %d us: %+v for %d ms", n, m, got, want)
			}
		}
	}
}
