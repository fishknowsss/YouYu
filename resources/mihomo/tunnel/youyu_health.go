// SPDX-License-Identifier: GPL-3.0-only
package tunnel

import (
	"os"
	"strings"
	"sync/atomic"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

// Remember only the last sequence of completed TCP failures. No target,
// account, request text or connection details are retained. One retried
// connection is a single result. Success on the hot path is an atomic read.
type failedDials struct {
	group string
	at    [3]time.Time
}

var desktopFailures atomic.Pointer[failedDials]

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
	for {
		var next *failedDials
		if err == nil {
			if old == nil || old.group != group {
				return
			}
		} else {
			next = &failedDials{group: group}
			if old != nil && old.group == group {
				next.at[0], next.at[1] = old.at[1], old.at[2]
			}
			next.at[2] = time.Now()
		}
		if desktopFailures.CompareAndSwap(old, next) {
			// Signal only the leading edge of a burst. No destination, group,
			// decision or configuration is sent over the process pipe.
			if next != nil && next.recent(next.at[2]) && (old == nil || old.group != group || !old.recent(next.at[2])) && os.Getenv("YOUYU_MANAGED_STDIN") == "1" {
				_, _ = os.Stdout.WriteString("YouYu route check\n")
			}
			return
		}
		old = desktopFailures.Load()
	}
}

func (f *failedDials) recent(now time.Time) bool {
	return !f.at[0].IsZero() && f.at[2].Sub(f.at[0]) <= 30*time.Second && now.Sub(f.at[2]) <= 15*time.Second
}

// RecentDialFailure is an advisory signal for the desktop, never permission
// to replace a selected route. A later success clears the signal.
func RecentDialFailure() (string, int64) {
	if f := desktopFailures.Load(); f != nil && f.recent(time.Now()) {
		return f.group, f.at[2].UnixMilli()
	}
	return "", 0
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
