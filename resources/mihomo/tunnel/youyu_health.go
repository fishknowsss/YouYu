// SPDX-License-Identifier: GPL-3.0-only
package tunnel

import (
	"errors"
	"maps"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

const (
	desktopFailureSlots   = 4
	desktopEventCap       = 16
	desktopHealthWindow   = 60 * time.Second
	desktopBurstWindow    = 30 * time.Second
	desktopBurstFresh     = 15 * time.Second
	desktopJitterFresh    = 15 * time.Second
	desktopBurstFailures  = 3
	desktopJitterMinFail  = 4
	desktopJitterMinTotal = 6
	desktopJitterFailPct  = 40
	desktopRecoverStreak  = 3
)

type dialEvent struct {
	at     time.Time
	failed bool
}

// DesktopDialHealth summarizes either a short hard failure burst or an
// elevated sliding-window failure rate on the active leaf outbound.
type DesktopDialHealth struct {
	Group       string
	Leaf        string
	At          int64
	RecentFails int
	RecentTotal int
	Burst       bool
}

// Different policy groups sharing a degraded leaf contribute to the same
// failure window, independent of the cumulative counters below.
type failedSlot struct {
	leaf          string
	group         string
	events        [desktopEventCap]dialEvent
	count         int
	consecutiveOK int
	lastFailAt    time.Time
	lastEventAt   time.Time
}

type failedDials struct {
	slots [desktopFailureSlots]failedSlot
	n     int
}

var (
	desktopFailures  atomic.Pointer[failedDials]
	desktopHealthNow = time.Now
)

func resolveDesktopLeaf(proxy C.Proxy) string {
	cur := proxy
	for i := 0; i < 16; i++ {
		switch cur.Type() {
		case C.Selector, C.URLTest, C.Fallback:
			next := cur.Unwrap(nil, false)
			if next == nil || next == cur || next.Name() == cur.Name() {
				return cur.Name()
			}
			cur = next
		default:
			return cur.Name()
		}
	}
	return cur.Name()
}

type DesktopDialTotals struct {
	Success   int64
	Failed    int64
	Timeout   int64
	ElapsedMS int64
	SquaredMS int64
	At        int64
}

var desktopDials struct {
	sync.Mutex
	byLeaf     map[string]DesktopDialTotals
	generation atomic.Uint64
}

type desktopDial struct {
	leaf       string
	start      time.Time
	generation uint64
}

func beginDesktopDial(proxy C.Proxy) desktopDial {
	switch proxy.Type() {
	case C.Selector, C.URLTest, C.Fallback:
		return desktopDial{generation: desktopDials.generation.Load(), leaf: resolveDesktopLeaf(proxy), start: time.Now()}
	}
	return desktopDial{}
}

// Successful dials carry the true chain. Failed attempts have no connection;
// if a selector changed during a dial, its attribution is ambiguous.
func (d desktopDial) finish(proxy C.Proxy, conn C.Conn, err error) {
	if d.leaf == "" || d.generation != desktopDials.generation.Load() {
		return
	}
	leaf := d.leaf
	if err == nil {
		if conn == nil || len(conn.Chains()) == 0 {
			return
		}
		leaf = conn.Chains()[0]
	} else if leaf != resolveDesktopLeaf(proxy) {
		return
	}
	switch leaf {
	case "", "DIRECT", "REJECT", "PASS", "COMPATIBLE", "REJECT-DROP":
		return
	}
	now := time.Now()
	ms := min(60000, max(1, now.Sub(d.start).Milliseconds()))
	desktopDials.Lock()
	if d.generation != desktopDials.generation.Load() {
		desktopDials.Unlock()
		return
	}
	if desktopDials.byLeaf == nil {
		desktopDials.byLeaf = make(map[string]DesktopDialTotals)
	}
	if _, ok := desktopDials.byLeaf[leaf]; !ok && len(desktopDials.byLeaf) >= 64 {
		var oldest string
		for name, sample := range desktopDials.byLeaf {
			if oldest == "" || sample.At < desktopDials.byLeaf[oldest].At {
				oldest = name
			}
		}
		delete(desktopDials.byLeaf, oldest)
	}
	total := desktopDials.byLeaf[leaf]
	if err == nil {
		total.Success++
		total.ElapsedMS += ms
		total.SquaredMS += ms * ms
	} else {
		total.Failed++
		if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
			total.Timeout++
		}
	}
	total.At = now.UnixMilli()
	desktopDials.byLeaf[leaf] = total
	desktopDials.Unlock()
	observeDialOutcome(proxy, leaf, err)
}

func resetDesktopDials() {
	desktopDials.Lock()
	desktopDials.generation.Add(1)
	desktopDials.byLeaf = nil
	desktopDials.Unlock()
}

func ReadDesktopDials() map[string]DesktopDialTotals {
	desktopDials.Lock()
	defer desktopDials.Unlock()
	return maps.Clone(desktopDials.byLeaf)
}

func observeDialOutcome(proxy C.Proxy, leaf string, err error) {
	old := desktopFailures.Load()
	if err == nil && old == nil {
		return
	}
	switch proxy.Type() {
	case C.Selector, C.URLTest, C.Fallback:
	default:
		return
	}
	group := proxy.Name()
	if leaf == "" {
		leaf = group
	}
	now := desktopHealthNow()
	for {
		var next *failedDials
		var signal bool
		if err == nil {
			if old == nil || !old.matchesLeafOrGroup(leaf, group) {
				return
			}
			var copied failedDials
			changed := false
			for i := 0; i < old.n; i++ {
				slot := old.slots[i]
				if slot.leaf != leaf && slot.group == group {
					// The policy group switched to a different healthy leaf.
					changed = true
					continue
				}
				if slot.leaf == leaf {
					slot.record(now, false)
					changed = true
					if slot.consecutiveOK >= desktopRecoverStreak || !slot.hasFailureInWindow(now) {
						continue
					}
					copied.slots[copied.n] = slot
					copied.n++
					continue
				}
				if now.Sub(slot.lastEventAt) > desktopHealthWindow {
					changed = true
					continue
				}
				copied.slots[copied.n] = slot
				copied.n++
			}
			if !changed {
				return
			}
			if copied.n > 0 {
				next = &copied
			}
		} else {
			var copied failedDials
			if old != nil {
				for i := 0; i < old.n; i++ {
					slot := old.slots[i]
					if slot.leaf == leaf || now.Sub(slot.lastEventAt) <= desktopHealthWindow {
						copied.slots[copied.n] = slot
						copied.n++
					}
				}
			}
			idx := copied.findLeaf(leaf)
			var wasActive, wasBurst bool
			if idx >= 0 {
				wasActive, wasBurst, _, _ = copied.slots[idx].evaluate(now)
				slot := &copied.slots[idx]
				slot.group = group
				slot.record(now, true)
			} else {
				target := copied.allocateSlot()
				slot := &copied.slots[target]
				*slot = failedSlot{leaf: leaf, group: group}
				slot.record(now, true)
				idx = target
			}
			nowActive, nowBurst, _, _ := copied.slots[idx].evaluate(now)
			signal = (nowActive && !wasActive) || (nowBurst && !wasBurst)
			next = &copied
		}
		if desktopFailures.CompareAndSwap(old, next) {
			// Signal only the leading edge of a burst or jitter threshold.
			// No destination, group, decision or configuration is sent over stdout.
			if signal && os.Getenv("YOUYU_MANAGED_STDIN") == "1" {
				_, _ = os.Stdout.WriteString("YouYu route check\n")
			}
			return
		}
		old = desktopFailures.Load()
	}
}

func (f *failedDials) matchesLeafOrGroup(leaf, group string) bool {
	for i := 0; i < f.n; i++ {
		if f.slots[i].leaf == leaf || f.slots[i].group == group {
			return true
		}
	}
	return false
}

func (f *failedDials) findLeaf(leaf string) int {
	for i := 0; i < f.n; i++ {
		if f.slots[i].leaf == leaf {
			return i
		}
	}
	return -1
}

func (f *failedDials) allocateSlot() int {
	if f.n < desktopFailureSlots {
		idx := f.n
		f.n++
		return idx
	}
	oldest := 0
	for i := 1; i < f.n; i++ {
		if f.slots[i].lastEventAt.Before(f.slots[oldest].lastEventAt) {
			oldest = i
		}
	}
	return oldest
}

func (s *failedSlot) record(now time.Time, failed bool) {
	// Drop events outside the sliding window before inserting the new sample.
	keep := 0
	for i := 0; i < s.count; i++ {
		if now.Sub(s.events[i].at) <= desktopHealthWindow {
			s.events[keep] = s.events[i]
			keep++
		}
	}
	s.count = keep
	if s.count == desktopEventCap {
		copy(s.events[:], s.events[1:])
		s.count--
	}
	s.events[s.count] = dialEvent{at: now, failed: failed}
	s.count++
	s.lastEventAt = now
	if failed {
		s.lastFailAt = now
		s.consecutiveOK = 0
	} else {
		s.consecutiveOK++
	}
}

func (s *failedSlot) hasFailureInWindow(now time.Time) bool {
	for i := s.count - 1; i >= 0; i-- {
		if now.Sub(s.events[i].at) > desktopHealthWindow {
			break
		}
		if s.events[i].failed {
			return true
		}
	}
	return false
}

func (s *failedSlot) evaluate(now time.Time) (active bool, burst bool, fails int, total int) {
	if s.count == 0 || s.lastFailAt.IsZero() {
		return false, false, 0, 0
	}
	var latestFailAt, thirdFailAt time.Time
	tailConsecFail := 0
	tailConsecOK := 0
	countingTailFail := true
	countingTailOK := true
	for i := s.count - 1; i >= 0; i-- {
		ev := s.events[i]
		if now.Sub(ev.at) > desktopHealthWindow {
			break
		}
		total++
		if ev.failed {
			fails++
			if latestFailAt.IsZero() {
				latestFailAt = ev.at
			}
			countingTailOK = false
			if countingTailFail {
				tailConsecFail++
				if tailConsecFail == desktopBurstFailures {
					thirdFailAt = ev.at
				}
			}
		} else {
			countingTailFail = false
			if countingTailOK {
				tailConsecOK++
			}
		}
	}
	if latestFailAt.IsZero() {
		return false, false, fails, total
	}
	if tailConsecFail >= desktopBurstFailures &&
		!thirdFailAt.IsZero() &&
		latestFailAt.Sub(thirdFailAt) <= desktopBurstWindow &&
		now.Sub(latestFailAt) <= desktopBurstFresh {
		return true, true, fails, total
	}
	if tailConsecOK < desktopRecoverStreak &&
		fails >= desktopJitterMinFail &&
		total >= desktopJitterMinTotal &&
		fails*100 >= total*desktopJitterFailPct &&
		now.Sub(latestFailAt) <= desktopJitterFresh {
		return true, false, fails, total
	}
	return false, false, fails, total
}

// RecentDialHealth is an advisory signal for the desktop, never permission
// to replace a manually pinned route.
func RecentDialHealth() DesktopDialHealth {
	f := desktopFailures.Load()
	if f == nil {
		return DesktopDialHealth{}
	}
	now := desktopHealthNow()
	var best DesktopDialHealth
	for i := 0; i < f.n; i++ {
		slot := &f.slots[i]
		active, burst, fails, total := slot.evaluate(now)
		if !active {
			continue
		}
		cand := DesktopDialHealth{
			Group:       slot.group,
			Leaf:        slot.leaf,
			At:          slot.lastFailAt.UnixMilli(),
			RecentFails: fails,
			RecentTotal: total,
			Burst:       burst,
		}
		if best.At == 0 || (cand.Burst && !best.Burst) || (cand.Burst == best.Burst && cand.At > best.At) {
			best = cand
		}
	}
	return best
}

// RecentDialFailure retains the original two-value accessor for compatibility.
func RecentDialFailure() (string, int64) {
	h := RecentDialHealth()
	return h.Group, h.At
}
