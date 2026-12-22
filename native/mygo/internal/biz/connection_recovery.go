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
	upload      int64
}
type codexRecovery struct {
	tracked      map[string]codexSample
	idle         map[string]struct{}
	lastRecovery time.Time
}

func matchCodexHost(c RuntimeConnectionStats, osName string) string {
	if strings.TrimSpace(c.ID) == "" || strings.ContainsAny(c.ID, "/\\\r\n") || c.ID == "." || c.ID == ".." || c.Metadata == nil || c.Download == nil || c.Upload == nil || *c.Download != 0 {
		return ""
	}
	meta := c.Metadata
	suffix := ""
	if osName == "windows" {
		suffix = ".exe"
	}
	process := path.Base(strings.ReplaceAll(strings.TrimSpace(meta.Process), "\\", "/"))
	if !strings.EqualFold(strings.TrimSpace(meta.Network), "tcp") {
		return ""
	}
	host := strings.ToLower(strings.TrimRight(strings.TrimSpace(meta.Host), "."))
	if meta.Process == "" && meta.PendingHTTPS {
		switch host {
		case "ws.chatgpt.com", "chatgpt.com", "api.openai.com":
			return host
		}
	}
	if !strings.EqualFold("codex"+suffix, process) && !strings.EqualFold("chatgpt"+suffix, process) {
		return ""
	}
	for _, domain := range codexDNSDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return host
		}
	}
	return ""
}

func initialCodexHost(c RuntimeConnectionStats, osName string) string {
	if c.Upload == nil || *c.Upload <= 0 || *c.Upload > 8192 {
		return ""
	}
	return matchCodexHost(c, osName)
}

// Observe only fresh controller samples. Multiple records in the same reply
// never count as confirmation. Losing a candidate resets its observation.
func (r *codexRecovery) observe(connections []RuntimeConnectionStats, now time.Time, osName string) (string, time.Time) {
	var id string
	var next time.Time
	var live map[string]codexSample
	var nextIdle map[string]struct{}
	for _, c := range connections {
		if c.Upload == nil || *c.Upload < 0 || *c.Upload > 8192 {
			continue
		}
		host := matchCodexHost(c, osName)
		if host == "" {
			continue
		}
		if *c.Upload == 0 {
			if nextIdle == nil {
				nextIdle = make(map[string]struct{})
			}
			nextIdle[c.ID] = struct{}{}
			continue
		}
		if _, seen := live[c.ID]; seen {
			continue
		}
		if live == nil {
			live = make(map[string]codexSample)
		}
		prev, ok := r.tracked[c.ID]
		_, wasIdle := r.idle[c.ID]
		confirmed := ok && prev.host == host && prev.start == c.Start && prev.upload == *c.Upload
		if !confirmed {
			start, err := time.Parse(time.RFC3339Nano, c.Start)
			if err != nil || start.After(now) || (ok && prev.upload != *c.Upload) || wasIdle {
				start = now
			}
			prev = codexSample{start, host, c.Start, *c.Upload}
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
	r.idle = nextIdle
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
			parent := t.sampleCtx
			if parent == nil {
				parent = context.Background()
			}
			ctx, cancel := context.WithTimeout(parent, 5*time.Second)
			defer cancel()
			stats, err := t.mihomo.readStats(ctx, true)
			if err == nil {
				t.observeCodexConnections(ctx, stats.Waiting, time.Now())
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
			t.onLog("ChatGPT 或 Codex 首包超时，连接清理未完成")
		} else {
			t.onLog("ChatGPT 或 Codex 首包超时，已断开无响应连接，等待应用重试")
		}
	}
}
