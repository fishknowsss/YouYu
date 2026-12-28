package update

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http/httptrace"
	"sync"
	"time"
)

// WithCheckObserver is configured before use. Only fixed labels and durations
// leave the transport, never a URL, resolver address, proxy or response body.
func (c *Client) WithCheckObserver(observer func(string)) *Client {
	c.observeCheck = observer
	return c
}

type checkPhase int

const (
	phaseConnecting checkPhase = iota
	phaseLookup
	phaseTCP
	phaseHandshake
	phaseWrite
	phaseHeader
	phaseBody
)

var phaseNames = [...]string{"建连", "DNS", "TCP", "TLS", "发送", "首字节", "读取"}

type checkTrace struct {
	mu               sync.Mutex
	started, changed time.Time
	stage            checkPhase
	spent            [len(phaseNames)]time.Duration
	seen             [len(phaseNames)]bool
}

func (t *checkTrace) mark(stage checkPhase) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// The response can arrive on the read loop before WroteRequest runs.
	if stage == phaseHeader && t.stage == phaseBody {
		return
	}
	if stage == phaseBody {
		t.seen[phaseHeader] = true
	}
	t.seen[stage] = true
	now := time.Now()
	t.spent[t.stage] += now.Sub(t.changed)
	t.changed, t.stage = now, stage
}

func (t *checkTrace) context(ctx context.Context) context.Context {
	t.started = time.Now()
	t.changed = t.started
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GetConn:           func(string) { t.mark(phaseConnecting) },
		DNSStart:          func(httptrace.DNSStartInfo) { t.mark(phaseLookup) },
		ConnectStart:      func(string, string) { t.mark(phaseTCP) },
		TLSHandshakeStart: func() { t.mark(phaseHandshake) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				t.mark(phaseWrite)
			}
		},
		GotConn: func(httptrace.GotConnInfo) { t.mark(phaseWrite) },
		WroteRequest: func(i httptrace.WroteRequestInfo) {
			if i.Err == nil {
				t.mark(phaseHeader)
			}
		},
		GotFirstResponseByte: func() { t.mark(phaseBody) },
	})
}

// The transport may still finish an abandoned dial after RoundTrip returns.
func (t *checkTrace) finish() (checkPhase, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	t.spent[t.stage] += now.Sub(t.changed)
	summary := fmt.Sprintf("%dms", now.Sub(t.started).Milliseconds())
	for _, p := range []checkPhase{phaseLookup, phaseTCP, phaseHandshake, phaseHeader} {
		if t.seen[p] {
			summary += fmt.Sprintf(" %s=%dms", phaseNames[p], t.spent[p].Milliseconds())
		}
	}
	return t.stage, summary
}

func (r checkResult) describe(path string) string {
	stage := phaseNames[r.stage]
	result := "验证通过"
	switch {
	case r.err == nil:
		stage = "验签"
	case errors.Is(r.err, context.DeadlineExceeded):
		result = "超时"
	case errors.Is(r.err, context.Canceled):
		result = "已取消"
	default:
		if r.err == errBadFeed || r.err == errBehind {
			stage = "验签"
		}
		result = r.err.Error()
		if code, ok := r.err.(responseStatus); ok {
			result = fmt.Sprintf("HTTP %d", int(code))
		}
	}
	return fmt.Sprintf("更新检查 %s %s %s %s %s", r.route.source, path, stage, result, r.timing)
}
