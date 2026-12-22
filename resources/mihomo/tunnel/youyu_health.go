// SPDX-License-Identifier: GPL-3.0-only
package tunnel

import (
	"os"
	"strings"
	"sync/atomic"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

const desktopFailureSlots = 4

// Aggregate completed TCP dial failures by resolved leaf outbound across a
// small fixed slot ring so multiple policy groups sharing one dead leaf do not
// clear each other's burst count. Success on the hot path stays an atomic read.
type failedSlot struct {
	leaf  string
	group string
	at    [3]time.Time
}

type failedDials struct {
	slots [desktopFailureSlots]failedSlot
	n     int
}

var (
	desktopFailures atomic.Pointer[failedDials]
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

func observeDesktopDial(proxy C.Proxy, err error) {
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
	leaf := resolveDesktopLeaf(proxy)
	if leaf == "" {
		leaf = group
	}
	now := desktopHealthNow()
	for {
		var next *failedDials
		var signal bool
		if err == nil {
			if old == nil {
				return
			}
			var copied failedDials
			removed := false
			for i := 0; i < old.n; i++ {
				slot := old.slots[i]
				if slot.leaf == leaf || slot.group == group {
					removed = true
					continue
				}
				copied.slots[copied.n] = slot
				copied.n++
			}
			if !removed {
				return
			}
			if copied.n > 0 {
				next = &copied
			}
		} else {
			var copied failedDials
			if old != nil {
				copied = *old
			}
			idx := copied.findLeaf(leaf)
			wasRecent := idx >= 0 && copied.slots[idx].recent(now)
			if idx >= 0 {
				slot := &copied.slots[idx]
				slot.group = group
				slot.at[0], slot.at[1], slot.at[2] = slot.at[1], slot.at[2], now
				signal = slot.recent(now) && !wasRecent
			} else {
				target := copied.allocateSlot(now)
				copied.slots[target] = failedSlot{leaf: leaf, group: group, at: [3]time.Time{{}, {}, now}}
			}
			next = &copied
		}
		if desktopFailures.CompareAndSwap(old, next) {
			// Signal only the leading edge of a burst. No destination, group,
			// decision or configuration is sent over the process pipe.
			if signal && os.Getenv("YOUYU_MANAGED_STDIN") == "1" {
				_, _ = os.Stdout.WriteString("YouYu route check\n")
			}
			return
		}
		old = desktopFailures.Load()
	}
}

func (f *failedDials) findLeaf(leaf string) int {
	for i := 0; i < f.n; i++ {
		if f.slots[i].leaf == leaf {
			return i
		}
	}
	return -1
}

func (f *failedDials) allocateSlot(now time.Time) int {
	if f.n < desktopFailureSlots {
		idx := f.n
		f.n++
		return idx
	}
	oldest := 0
	for i := 1; i < f.n; i++ {
		if f.slots[i].at[2].Before(f.slots[oldest].at[2]) {
			oldest = i
		}
	}
	return oldest
}

func (s *failedSlot) recent(now time.Time) bool {
	return !s.at[0].IsZero() && s.at[2].Sub(s.at[0]) <= 30*time.Second && now.Sub(s.at[2]) <= 15*time.Second
}

// RecentDialFailure is an advisory signal for the desktop, never permission
// to replace a selected route. A later success on the same leaf clears it.
func RecentDialFailure() (string, int64) {
	f := desktopFailures.Load()
	if f == nil {
		return "", 0
	}
	now := desktopHealthNow()
	bestIdx := -1
	for i := 0; i < f.n; i++ {
		if !f.slots[i].recent(now) {
			continue
		}
		if bestIdx < 0 || f.slots[i].at[2].After(f.slots[bestIdx].at[2]) {
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return "", 0
	}
	return f.slots[bestIdx].group, f.slots[bestIdx].at[2].UnixMilli()
}

// Strict mode resolves a process only when a rule asks for it. Domain
// routing and global mode normally bypass that lookup. Fill the gap after
// routing so it cannot change the chosen outbound or enable global tracking.
func desktopNeedsProcess(md *C.Metadata) bool {
	if md.NetWork != C.TCP || md.Process != "" || md.Type == C.INNER || md.Host == "" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(md.Host, "."))
	for _, suffix := range []string{"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}
