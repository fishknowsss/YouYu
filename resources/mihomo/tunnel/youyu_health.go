// SPDX-License-Identifier: GPL-3.0-only
package tunnel

import (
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
			return
		}
		old = desktopFailures.Load()
	}
}

// RecentDialFailure is an advisory signal for the desktop, never permission
// to replace a selected route. A later success clears the signal.
func RecentDialFailure() (string, int64) {
	if f := desktopFailures.Load(); f != nil && !f.at[0].IsZero() && f.at[2].Sub(f.at[0]) <= 30*time.Second && time.Since(f.at[2]) <= 15*time.Second {
		return f.group, f.at[2].UnixMilli()
	}
	return "", 0
}
