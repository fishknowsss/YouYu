// SPDX-License-Identifier: GPL-3.0-only
package tunnel

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

type stubDesktopProxy struct {
	C.Proxy
	name string
	typ  C.AdapterType
	next C.Proxy
}

func (p *stubDesktopProxy) Name() string                     { return p.name }
func (p *stubDesktopProxy) Type() C.AdapterType              { return p.typ }
func (p *stubDesktopProxy) Unwrap(*C.Metadata, bool) C.Proxy { return p.next }

func TestYouYuDialFailures(t *testing.T) {
	t.Run("sharedLeafAcrossGroupsAggregates", func(t *testing.T) {
		origNow := desktopHealthNow
		t.Cleanup(func() {
			desktopHealthNow = origNow
			desktopFailures.Store(nil)
		})
		now := time.Unix(1700000000, 0)
		desktopHealthNow = func() time.Time { return now }
		desktopFailures.Store(nil)

		badLeaf := &stubDesktopProxy{name: "JP-01", typ: C.Shadowsocks}
		directLeaf := &stubDesktopProxy{name: "DIRECT", typ: C.Direct}
		autoGroup := &stubDesktopProxy{name: "自动选择", typ: C.URLTest, next: badLeaf}
		primaryGroup := &stubDesktopProxy{name: "节点选择", typ: C.Selector, next: autoGroup}
		aiGroup := &stubDesktopProxy{name: "AI", typ: C.Selector, next: primaryGroup}
		devGroup := &stubDesktopProxy{name: "开发平台", typ: C.Selector, next: primaryGroup}
		appleGroup := &stubDesktopProxy{name: "苹果服务", typ: C.Selector, next: directLeaf}

		dialErr := errors.New("dial timeout")
		observeDesktopDial(aiGroup, dialErr)
		now = now.Add(time.Second)
		observeDesktopDial(devGroup, dialErr)
		if g, at := RecentDialFailure(); g != "" || at != 0 {
			t.Fatalf("triggered before 3 failures: %q %d", g, at)
		}
		// Success on an unrelated leaf must not reset failures on JP-01.
		observeDesktopDial(appleGroup, nil)
		now = now.Add(time.Second)
		observeDesktopDial(primaryGroup, dialErr)

		g, at := RecentDialFailure()
		if g != "节点选择" || at != now.UnixMilli() {
			t.Fatalf("shared leaf failures did not aggregate: group=%q at=%d", g, at)
		}
		// Single success clears burst state but retains failure history in the
		// sliding window; 3 consecutive successes fully recover and clear the slot.
		now = now.Add(time.Second)
		observeDesktopDial(aiGroup, nil)
		if desktopFailures.Load() == nil {
			t.Fatal("single success unexpectedly wiped sliding-window history")
		}
		now = now.Add(time.Second)
		observeDesktopDial(aiGroup, nil)
		now = now.Add(time.Second)
		observeDesktopDial(aiGroup, nil)
		if g, at := RecentDialFailure(); g != "" || at != 0 || desktopFailures.Load() != nil {
			t.Fatalf("3 consecutive successes did not recover leaf: group=%q at=%d", g, at)
		}
	})

	t.Run("intermittentJitterDetectedBySlidingWindow", func(t *testing.T) {
		origNow := desktopHealthNow
		t.Cleanup(func() {
			desktopHealthNow = origNow
			desktopFailures.Store(nil)
		})
		now := time.Unix(1700000200, 0)
		desktopHealthNow = func() time.Time { return now }
		desktopFailures.Store(nil)

		flaky := &stubDesktopProxy{name: "HK-Flaky", typ: C.Shadowsocks}
		primary := &stubDesktopProxy{name: "节点选择", typ: C.Selector, next: flaky}
		dialErr := errors.New("tls handshake timeout")

		// Interleaved failures and successes never hit 3 consecutive failures,
		// yet 4/7 (~57%) failures within 60s must trigger sliding-window degradation.
		pattern := []bool{true, false, true, false, true, false, true}
		for i, failed := range pattern {
			if failed {
				observeDesktopDial(primary, dialErr)
			} else {
				observeDesktopDial(primary, nil)
			}
			if i < len(pattern)-1 {
				if h := RecentDialHealth(); h.At != 0 {
					t.Fatalf("triggered too early at step %d: %+v", i, h)
				}
			}
			now = now.Add(2 * time.Second)
		}
		h := RecentDialHealth()
		if h.Group != "节点选择" || h.At == 0 || h.Burst || h.RecentFails != 4 || h.RecentTotal != 7 {
			t.Fatalf("intermittent jitter not detected: %+v", h)
		}

		// A single success does not silence ongoing jitter.
		observeDesktopDial(primary, nil)
		if h2 := RecentDialHealth(); h2.At == 0 {
			t.Fatalf("single success prematurely cleared sliding-window jitter: %+v", h2)
		}

		// Three consecutive successes recover the leaf cleanly.
		now = now.Add(time.Second)
		observeDesktopDial(primary, nil)
		now = now.Add(time.Second)
		observeDesktopDial(primary, nil)
		if h3 := RecentDialHealth(); h3.At != 0 || desktopFailures.Load() != nil {
			t.Fatalf("3 consecutive successes did not clear jitter: %+v", h3)
		}
	})

	t.Run("sameGroupSwitchToHealthyClearsFailure", func(t *testing.T) {
		origNow := desktopHealthNow
		t.Cleanup(func() {
			desktopHealthNow = origNow
			desktopFailures.Store(nil)
		})
		now := time.Unix(1700000050, 0)
		desktopHealthNow = func() time.Time { return now }
		desktopFailures.Store(nil)

		stuck := &stubDesktopProxy{name: "Stuck", typ: C.Http}
		healthy := &stubDesktopProxy{name: "Healthy", typ: C.Direct}
		unrelated := &stubDesktopProxy{name: "DirectLeaf", typ: C.Direct}
		selector := &stubDesktopProxy{name: "节点选择", typ: C.Selector, next: stuck}
		global := &stubDesktopProxy{name: "GLOBAL", typ: C.Selector, next: selector}
		otherGroup := &stubDesktopProxy{name: "苹果服务", typ: C.Selector, next: unrelated}

		dialErr := errors.New("502 bad gateway")
		for i := 0; i < 3; i++ {
			observeDesktopDial(global, dialErr)
			now = now.Add(time.Second)
		}
		if g, at := RecentDialFailure(); g != "GLOBAL" || at == 0 {
			t.Fatalf("expected GLOBAL failure burst, got %q %d", g, at)
		}

		// Unrelated group succeeding on another leaf must not clear GLOBAL's failure.
		observeDesktopDial(otherGroup, nil)
		if g, at := RecentDialFailure(); g != "GLOBAL" || at == 0 {
			t.Fatalf("unrelated group success cleared GLOBAL failure: %q %d", g, at)
		}

		// Switching GLOBAL's target to Healthy and succeeding clears GLOBAL's stale failure.
		selector.next = healthy
		observeDesktopDial(global, nil)
		if g, at := RecentDialFailure(); g != "" || at != 0 {
			t.Fatalf("working connection on switched group did not clear failure: %q %d", g, at)
		}
	})

	t.Run("independentLeavesSlotRingAndExpiry", func(t *testing.T) {
		origNow := desktopHealthNow
		t.Cleanup(func() {
			desktopHealthNow = origNow
			desktopFailures.Store(nil)
		})
		now := time.Unix(1700000100, 0)
		desktopHealthNow = func() time.Time { return now }
		desktopFailures.Store(nil)

		leafA := &stubDesktopProxy{name: "Slow", typ: C.Http}
		leafB := &stubDesktopProxy{name: "Fast", typ: C.Http}
		primary := &stubDesktopProxy{name: "节点选择", typ: C.Selector, next: leafA}
		release := &stubDesktopProxy{name: "YouYu GitHub 下载", typ: C.Selector, next: leafB}
		dialErr := errors.New("connection refused")

		for i := 0; i < 3; i++ {
			observeDesktopDial(release, dialErr)
			now = now.Add(time.Second)
		}
		releaseBurstAt := now.Add(-time.Second).UnixMilli()
		// A single failure on another leaf must not overwrite the triggered burst.
		observeDesktopDial(primary, dialErr)
		g, at := RecentDialFailure()
		if g != "YouYu GitHub 下载" || at != releaseBurstAt {
			t.Fatalf("unrelated leaf overwrote burst: group=%q at=%d want=%d", g, at, releaseBurstAt)
		}
		// After 15s inactivity window, failure expires.
		now = now.Add(16 * time.Second)
		if g, at := RecentDialFailure(); g != "" || at != 0 {
			t.Fatalf("expired burst still reported: %q %d", g, at)
		}
		// Slot ring bounds capacity when more than desktopFailureSlots leaves fail.
		for i := 0; i < desktopFailureSlots+3; i++ {
			leaf := &stubDesktopProxy{name: "leaf-" + string(rune('a'+i)), typ: C.Http}
			grp := &stubDesktopProxy{name: "grp-" + string(rune('a'+i)), typ: C.Selector, next: leaf}
			observeDesktopDial(grp, dialErr)
			now = now.Add(time.Millisecond)
		}
		if f := desktopFailures.Load(); f == nil || f.n != desktopFailureSlots {
			t.Fatalf("slot ring size out of bounds: %+v", f)
		}
	})
}

func observeDesktopDial(proxy C.Proxy, err error) {
	observeDialOutcome(proxy, resolveDesktopLeaf(proxy), err)
}

type desktopTestConn struct {
	C.Conn
	route C.Chain
}

func (c desktopTestConn) Chains() C.Chain { return c.route }

func TestYouYuDialCountersFollowRealExit(t *testing.T) {
	resetDesktopDials()
	t.Cleanup(func() { resetDesktopDials(); desktopFailures.Store(nil) })
	a := &stubDesktopProxy{name: "A", typ: C.Http}
	b := &stubDesktopProxy{name: "B", typ: C.Http}
	sel := &stubDesktopProxy{name: "AI", typ: C.Selector, next: a}
	d := beginDesktopDial(sel)
	sel.next = b
	d.finish(sel, desktopTestConn{route: C.Chain{"A", "AI"}}, nil)
	d.finish(sel, nil, context.DeadlineExceeded)
	beginDesktopDial(sel).finish(sel, nil, fmt.Errorf("failed to create session: %w", context.DeadlineExceeded))
	totals := ReadDesktopDials()
	if len(totals) != 2 || totals["A"].Success != 1 || totals["A"].Failed != 0 || totals["B"].Timeout != 1 || totals["B"].Failed != 1 {
		t.Fatal("misattributed dial", totals)
	}
	resetDesktopDials()
	d.finish(sel, desktopTestConn{route: C.Chain{"A", "AI"}}, nil)
	if len(ReadDesktopDials()) != 0 {
		t.Fatal("late dial crossed config replacement")
	}
}
