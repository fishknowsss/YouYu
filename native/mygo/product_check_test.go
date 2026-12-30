//go:build youyucheck

package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
)

func TestNativeDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		deadline := time.Now().Add(12 * time.Second)
		err := nativeBy(deadline, func(ctx context.Context) bool {
			if got, ok := ctx.Deadline(); !ok || !got.Equal(deadline) {
				t.Fatal("missing shared deadline")
			}
			<-ctx.Done()
			return true
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("accepted late success: %v", err)
		}
		if err := nativeBy(deadline, func(context.Context) bool { t.Fatal("expired probe ran"); return true }); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if err := nativePageUntil(func(context.Context) bool { return true }); err != nil {
			t.Fatal(err)
		}
	})
}

func TestReopenRevealWakesWithinDeadlineAndRechecksWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const delay = 2991 * time.Millisecond
		revealed := make(chan struct{})
		time.AfterFunc(delay, func() { close(revealed) })
		replaced := new(mygo.Window)
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if phase := reopenPhase(ctx, replaced, revealed); phase != "window replaced" || time.Since(start) != delay {
			t.Fatalf("reveal at %v: %s", time.Since(start), phase)
		}
		// A lost signal shares the remaining budget, even between polling ticks.
		reopenPhase(ctx, replaced, make(chan struct{}))
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) || time.Since(start) != 3*time.Second {
			t.Fatalf("waited %v: %v", time.Since(start), ctx.Err())
		}
	})
}

func TestFirstPaintConfirmation(t *testing.T) {
	first := readReopenTiming(`{"shell":1123,"frame":1282,"painted":0,"now":1689,"hidden":false}`)
	if !first.canConfirm("waiting for first paint", true) || first.paintedInTime() {
		t.Fatal("first frame may extend observation but cannot pass without paint")
	}
	painted := readReopenTiming(`{"painted":1781,"now":1847,"hidden":false}`)
	if !painted.canConfirm("waiting for first paint", true) || !painted.paintedInTime() {
		t.Fatal("visible WebKit document already painted within its deadline")
	}
	// AppKit can finish setting opacity while the 3-second timer fires,
	// before the verifier has had a chance to check the document.
	boundary := readReopenTiming(`{"origin":1363,"frame":1188,"painted":1636,"now":1650,"hidden":false}`)
	if !boundary.canConfirm("deadline exceeded", true) {
		t.Fatal("a painted window lost confirmation because its opacity was already restored")
	}
	if first.canConfirm("deadline exceeded", true) || boundary.canConfirm("deadline exceeded", false) ||
		boundary.canConfirm("evaluation failed", true) || boundary.canConfirm("window replaced", true) {
		t.Fatal("retried an unpainted, previously checked, or replaced document")
	}
	boundary.Now = 3000
	if boundary.canConfirm("deadline exceeded", true) || boundary.canConfirm("waiting for first paint", true) {
		t.Fatal("started confirmation too late")
	}
	for _, state := range []string{
		"", `{"painted":0,"now":1847,"hidden":false}`,
		`{"painted":1781,"now":1847,"hidden":true}`,
		`{"painted":1781,"now":1847}`,
		`{"painted":1781,"now":1234,"hidden":false}`,
		`{"painted":3000,"now":3100,"hidden":false}`,
	} {
		if doc := readReopenTiming(state); doc.canConfirm("waiting for first paint", true) || doc.canConfirm("deadline exceeded", true) || doc.paintedInTime() {
			t.Errorf("unexpected confirmation for %q", state)
		}
	}
}

func TestReopenDiagnosticFailures(t *testing.T) {
	const timing = `{"painted":1781,"now":1847,"hidden":false}`
	if documentTiming(timing, nil) != timing {
		t.Fatal("lost document timing")
	}
	seen := map[string]bool{}
	for _, phase := range []string{
		reopenDiagnostic(nil, time.Now()),
		documentTiming(timing, context.DeadlineExceeded),
		documentTiming(nil, errors.New(timing)),
		documentTiming(nil, nil),
	} {
		if phase == "" || seen[phase] || readReopenTiming(phase).canConfirm("waiting for first paint", true) {
			t.Fatalf("ambiguous failure or accepted an unavailable document: %q", phase)
		}
		seen[phase] = true
	}
}
