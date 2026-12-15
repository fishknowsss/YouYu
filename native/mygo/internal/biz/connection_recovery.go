package biz

import (
	"context"
	"path"
	"runtime"
	"strings"
	"time"
)

const (
	codexStall    = 8 * time.Second
	codexCooldown = 30 * time.Second
)

type codexSample struct {
	started     time.Time
	host, start string
}
type codexRecovery struct {
	tracked      map[string]codexSample
	lastRecovery time.Time
}

func initialCodexHost(c RuntimeConnectionStats, osName string) string {
	if strings.TrimSpace(c.ID) == "" || strings.ContainsAny(c.ID, "/\\\r\n") || c.ID == "." || c.ID == ".." || c.Metadata == nil || c.Download == nil || c.Upload == nil || *c.Download != 0 || *c.Upload < 0 || *c.Upload > 8192 {
		return ""
	}
	meta := c.Metadata
	expected := "codex"
	if osName == "windows" {
		expected = "codex.exe"
	}
	process := path.Base(strings.ReplaceAll(strings.TrimSpace(meta.Process), "\\", "/"))
	if !strings.EqualFold(expected, process) || !strings.EqualFold(strings.TrimSpace(meta.Network), "tcp") {
		return ""
	}
	host := strings.ToLower(strings.TrimRight(strings.TrimSpace(meta.Host), "."))
	for _, domain := range codexDNSDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return host
		}
	}
	return ""
}

// Observe only fresh controller samples. Multiple records in the same reply
// never count as confirmation. Losing a candidate resets its observation.
func (r *codexRecovery) observe(connections []RuntimeConnectionStats, now time.Time, osName string) (string, time.Time) {
	var id string
	var next time.Time
	var live map[string]codexSample
	for _, c := range connections {
		host := initialCodexHost(c, osName)
		if host == "" {
			continue
		}
		if _, seen := live[c.ID]; seen {
			continue
		}
		if live == nil {
			live = make(map[string]codexSample)
		}
		prev, ok := r.tracked[c.ID]
		confirmed := ok && prev.host == host && prev.start == c.Start
		if !confirmed {
			start, err := time.Parse(time.RFC3339Nano, c.Start)
			if err != nil || start.After(now) {
				start = now
			}
			prev = codexSample{start, host, c.Start}
		}
		live[c.ID] = prev
		ready := prev.started.Add(codexStall)
		if until := r.lastRecovery.Add(codexCooldown); until.After(ready) {
			ready = until
		}
		if confirmed && !now.Before(ready) && id == "" {
			id = c.ID
		}
		if next.IsZero() || ready.Before(next) {
			next = ready
		}
	}
	r.tracked = live
	if id != "" {
		delete(r.tracked, id)
		r.lastRecovery = now
		next = time.Time{}
	}
	return id, next
}

func (t *TrafficTracker) observeCodexConnections(ctx context.Context, conns []RuntimeConnectionStats, now time.Time) {
	id, next := t.recovery.observe(conns, now, runtime.GOOS)
	// flushMu serializes samples and rechecks with Stop. Never let a timer
	// belonging to a previous session act on a newly launched controller.
	if t.recheck != nil {
		t.recheck.Stop()
		t.recheck = nil
	}
	if !next.IsZero() && next.Before(now.Add(10*time.Second)) {
		epoch := t.stopCh
		var pending *time.Timer
		pending = time.AfterFunc(max(next.Sub(now), 100*time.Millisecond), func() {
			t.flushMu.Lock()
			defer t.flushMu.Unlock()
			if t.recheck != pending || t.stopCh != epoch || epoch == nil {
				return
			}
			t.recheck = nil
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			stats, err := t.mihomo.GetRuntimeStats(ctx, true)
			if err == nil {
				t.observeCodexConnections(ctx, stats.Connections, time.Now())
			}
		})
		t.recheck = pending
	}
	if id == "" {
		return
	}
	err := t.mihomo.CloseConnection(ctx, id)
	if err == nil {
		err = t.mihomo.FlushDNSCache(ctx)
	}
	if t.onLog != nil {
		if err != nil {
			t.onLog("未能恢复无响应的 Codex 连接")
		} else {
			t.onLog("已恢复无响应的 Codex 连接")
		}
	}
}
