// SPDX-License-Identifier: GPL-3.0-only
package statistic

import (
	"github.com/metacubex/mihomo/component/process"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/metacubex/mihomo/common/utils"
	C "github.com/metacubex/mihomo/constant"
)

type DesktopKey struct {
	Owner  string `json:"owner"`
	App    string `json:"app"`
	Domain string `json:"domain"`
	Node   string `json:"node"`
	Hour   int64  `json:"hour"`
}
type DesktopRecord struct {
	DesktopKey
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}
type DesktopBatch struct {
	ID   string          `json:"id"`
	Rows []DesktopRecord `json:"rows"`
	More bool            `json:"more,omitempty"`
}

var resolvePeer = resolveSystemPeer

type systemPeer struct {
	network string
	ip      netip.Addr
	port    int
	meter   *desktopMeter
}

var systemQueue = make(chan systemPeer, 128)
var startSystem sync.Once

func resolveSystemPeer(md *C.Metadata, m *desktopMeter) {
	startSystem.Do(func() {
		go func() {
			for p := range systemQueue {
				_, path, err := process.FindProcessName(p.network, p.ip, p.port)
				if err == nil {
					if app := applicationName("", path); app != "" {
						p.meter.resolved.Store(&app)
					}
				}
			}
		}()
	})
	select {
	case systemQueue <- systemPeer{md.NetWork.String(), md.SrcIP, int(md.SrcPort), m}:
	default:
	}
}

type desktopMeter struct {
	resolved atomic.Pointer[string]
	key      DesktopKey
	up, down int64
}
type desktopLedger struct {
	mu      sync.Mutex
	hour    atomic.Int64
	changes map[DesktopKey]DesktopRecord
	pending *DesktopBatch
}

func newDesktopMeter(conn C.Connection, md *C.Metadata) *desktopMeter {
	transport, ok := conn.(interface{ YouYuProxied() bool })
	if !ok || !transport.YouYuProxied() || md == nil || md.YouYuOwner == "" || len(conn.Chains()) == 0 {
		return nil
	}
	app := applicationName(md.Process, md.ProcessPath)
	host := strings.TrimSuffix(strings.ToLower(md.Host), ".")
	if host == "" {
		host = strings.TrimSuffix(strings.ToLower(md.SniffHost), ".")
	}
	if _, err := netip.ParseAddr(host); err == nil || len(host) > 253 || strings.ContainsAny(host, "/\\@?#: \r\n\x00") {
		host = ""
	}
	m := &desktopMeter{key: DesktopKey{Owner: md.YouYuOwner, App: strings.Clone(app), Domain: strings.Clone(host), Node: conn.Chains()[0]}}
	if app == "" && md.SrcPort != 0 && (md.SrcIP.IsLoopback() || md.Type == C.TUN) {
		resolvePeer(md, m)
	}
	return m
}

func applicationName(process, path string) string {
	app := filepath.Base(process)
	if app == "." || app == "" {
		app = filepath.Base(path)
	}
	// A macOS helper can be several bundles below its owning application.
	if prefix, _, ok := strings.Cut(path, ".app/"); ok {
		app = filepath.Base(prefix)
	}
	if app == "." || len(app) > 256 || strings.ContainsAny(app, "/\\\r\n\x00") {
		app = ""
	}
	return app
}

func (t *TrackerInfo) DesktopApp() string {
	if t.usage == nil {
		return ""
	}
	if n := t.usage.resolved.Load(); n != nil {
		return *n
	}
	return t.usage.key.App
}

// Reuse the core's byte counters. No metadata lookup, locks or allocations
// are added to Read, Write or the zero-copy callbacks.
func (l *desktopLedger) count(t *TrackerInfo, hour int64) {
	if t == nil || t.usage == nil {
		return
	}
	u := t.usage
	l.mu.Lock()
	defer l.mu.Unlock()
	up, down := t.UploadTotal.Load(), t.DownloadTotal.Load()
	if up == u.up && down == u.down {
		return
	}
	k := u.key
	if n := u.resolved.Load(); n != nil {
		k.App = *n
	}
	k.Hour = hour
	if l.changes == nil {
		l.changes = make(map[DesktopKey]DesktopRecord)
	}
	v := l.changes[k]
	v.DesktopKey = k
	v.Up += max(0, up-u.up)
	v.Down += max(0, down-u.down)
	u.up, u.down = up, down
	l.changes[k] = v
}

func (m *Manager) collectUsage(hour int64) {
	m.Range(func(c Tracker) bool { m.usage.count(c.Info(), hour); return true })
}
func (m *Manager) rotateUsage(hour int64) {
	if m.usage.hour.Load() == hour {
		return
	}
	if old := m.usage.hour.Swap(hour); old > 0 && old < hour {
		m.collectUsage(old)
	}
}

func (m *Manager) DesktopUsage(ack string) *DesktopBatch {
	hour := time.Now().Unix() / 3600
	m.rotateUsage(hour)
	m.collectUsage(hour)
	return m.usage.batch(ack)
}

// A lost response must not drop short-lived connections. Retry the same
// immutable batch until the desktop confirms its local transaction.
func (l *desktopLedger) batch(ack string) *DesktopBatch {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pending != nil {
		if l.pending.ID != ack {
			b := *l.pending
			b.More = len(l.changes) > 0
			return &b
		}
		l.pending = nil
	}
	if len(l.changes) == 0 {
		return nil
	}
	const maxRows = 1024
	b := &DesktopBatch{ID: utils.NewUUIDV4().String(), Rows: make([]DesktopRecord, 0, min(len(l.changes), maxRows))}
	for k, v := range l.changes {
		b.Rows = append(b.Rows, v)
		delete(l.changes, k)
		if len(b.Rows) == maxRows {
			break
		}
	}
	b.More = len(l.changes) > 0
	if !b.More && len(b.Rows) > 256 {
		l.changes = nil
	}
	l.pending = b
	return b
}
