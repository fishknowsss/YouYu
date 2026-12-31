package biz

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// A single isolated origin supplies both subscriptions and an HTTP target.
// The transport below refuses to dial anything except this instance's listener.
type deliveryFixture struct {
	server                                       *httptest.Server
	configs, managed, bad, original, replacement atomic.Int32
	waiting                                      chan struct{}
}

func localDelivery(t *testing.T) (*Service, *deliveryFixture) {
	t.Helper()
	f := &deliveryFixture{waiting: make(chan struct{}, 1)}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/good", "/same":
			if r.URL.Path == "/good" {
				f.original.Add(1)
			} else {
				f.replacement.Add(1)
			}
			fmt.Fprint(w, "proxies: [{name: first, type: direct}, {name: chosen, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [first, chosen]}]\nrules: [\"MATCH,节点选择\"]\n")
		case "/waiting":
			f.waiting <- struct{}{}
			<-r.Context().Done()
		case "/bad":
			f.bad.Add(1)
			fmt.Fprint(w, "proxies: [{name: private-invalid-node, type: invalid-transport}]\n")
		case "/missing":
			f.managed.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/api/activate":
			fmt.Fprint(w, `{"name":"fixture","userId":"u","deviceId":"d","traffic":{"date":"2026-12-16"}}`)
		case "/api/config":
			f.configs.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/forward":
			fmt.Fprint(w, "delivered by the active local core")
		default:
			t.Error("unexpected local endpoint")
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.server.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Mode, st.Strategy, st.SelectedNode = f.server.URL+"/good", "subscription", "global", "manual", "chosen"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	return s, f
}

func (f *deliveryFixture) forward(t *testing.T, s *Service) {
	t.Helper()
	target, err := url.Parse(s.proxyURL())
	if err != nil || target.Host == "" {
		t.Fatal("no active local listener", err)
	}
	transport := &http.Transport{Proxy: http.ProxyURL(target), DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != target.Host {
			return nil, fmt.Errorf("unexpected direct dial")
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	r, err := client.Get(f.server.URL + "/forward")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 128))
	if err != nil || r.StatusCode != 200 || string(data) != "delivered by the active local core" {
		t.Fatal("loopback forwarding failed", r.StatusCode, err)
	}
}

func reopenDelivery(t *testing.T, s *Service) *Service {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := NewService(s.opts)
	if err != nil {
		t.Fatal("reopen", err)
	}
	t.Cleanup(func() {
		if err := next.Close(); err != nil {
			t.Error(err)
		}
	})
	return next
}

func (f *deliveryFixture) checkLocal(t *testing.T, s *Service) {
	t.Helper()
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if snap.SubscriptionURL != f.server.URL+"/good" || snap.Status != "running" || snap.Mode != "global" || snap.Strategy != "manual" || snap.CurrentNode != "chosen" {
		t.Fatalf("original local session not preserved: status=%s mode=%s strategy=%s node=%s", snap.Status, snap.Mode, snap.Strategy, snap.CurrentNode)
	}
	f.forward(t, s)
}

func TestLiveEasyStartRollback(t *testing.T) {
	t.Parallel()
	s, f := localDelivery(t)
	callSnapshot(t, s, "start", "[]")
	f.checkLocal(t, s)
	callSnapshot(t, s, "stop", "[]")
	path := s.settings.filePath
	previous, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"/bad", "/missing"} {
		args := fmt.Sprintf(`[{"subscriptionUrl":%q,"mode":"rule","strategy":"auto","selectedNode":null},"easy-start"]`, f.server.URL+suffix)
		if _, err := s.Dispatch(t.Context(), "saveSettings", []byte(args)); err == nil || s.isRunning() || s.mihomo.IsRunning() {
			t.Fatal("invalid easy-start accepted")
		}
		saved, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(previous, saved) {
			t.Errorf("%s overwrote the last successful settings", suffix)
		}
		local, err := s.settings.Read()
		if err != nil || local.LocalSubscriptionURL != f.server.URL+"/good" || local.Strategy != "manual" || local.Mode != "global" || local.SelectedNode != "chosen" {
			t.Errorf("failed easy-start changed saved source or route, mode=%s strategy=%s selected=%s", local.Mode, local.Strategy, local.SelectedNode)
		}
	}
	s = reopenDelivery(t, s)
	callSnapshot(t, s, "start", "[]")
	f.checkLocal(t, s)
	t.Log("both rejected candidates retained disk settings, restarted on chosen and forwarded HTTP")
}

func TestLiveRunningSourceRollbackAndSameBody(t *testing.T) {
	t.Parallel()
	s, f := localDelivery(t)
	callSnapshot(t, s, "start", "[]")
	before := s.mihomo.tunnelTarget()
	change := func(path string) error {
		_, err := s.Dispatch(t.Context(), "saveSettings", []byte(fmt.Sprintf(`[{"subscriptionUrl":%q},"advanced-save"]`, f.server.URL+path)))
		return err
	}
	if err := change("/bad"); err == nil {
		t.Fatal("accepted rejected live settings")
	}
	f.checkLocal(t, s)
	if err := change("/same"); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "updateSubscription", "[]")
	if s.mihomo.tunnelTarget() != before || s.mihomo.LoadedSubscriptionURL() != f.server.URL+"/same" || f.replacement.Load() != 2 || f.original.Load() != 1 {
		t.Fatal("same content failed to switch source or restarted the core")
	}
	f.forward(t, s)
}

type handoffNetwork struct {
	*privateNetwork
	uplink      string
	resolutions int
}

func (p *handoffNetwork) ResolvePhysicalUplink(context.Context) (string, error) {
	p.resolutions++
	return p.uplink, nil
}

func TestLiveTunnelStartupHandoff(t *testing.T) {
	s, _ := localDelivery(t)
	p := &handoffNetwork{privateNetwork: s.platform.(*privateNetwork), uplink: "en0"}
	s.platform, s.mihomo.platform = p, p
	s.opts.TunnelCall = func(_ context.Context, op string, _ TunnelTarget) error {
		if op == "start" {
			p.uplink = "en9"
		}
		return nil
	}
	callSnapshot(t, s, "saveSettings", `[{"tunEnabled":true,"systemProxyEnabled":false}]`)
	callSnapshot(t, s, "start", "[]")
	ports := s.mihomo.Ports()
	emit := s.networkEvents(t.Context())
	emit(`{"services":["ethernet"],"uplink":"en9"}`)
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if got := s.mihomo.LoadedInterface(); got != p.uplink || s.mihomo.Ports() != ports || snap.CurrentNode != "chosen" {
		t.Fatalf("first notification left interface %q, node %q, error %q", got, snap.CurrentNode, snap.Diagnostics.LastError)
	}
	var cfg struct {
		Interface string `json:"interface-name"`
	}
	if err := s.mihomo.ctrlRequest(t.Context(), http.MethodGet, "/configs", nil, &cfg); err != nil || cfg.Interface != p.uplink {
		t.Fatal("core still bound to", cfg.Interface, err)
	}
	before := p.resolutions
	emit(`{"services":["ethernet"],"uplink":"en9"}`)
	s.networkEvents(t.Context())(`{"uplink":"en9","route":"wired"}`)
	if p.resolutions != before || p.claims.Load() != 0 {
		t.Fatal("repeated handoff or modified system proxy")
	}
}

func TestLiveDisableTunnelReloadFailure(t *testing.T) {
	s, _ := localDelivery(t)
	p := &handoffNetwork{privateNetwork: s.platform.(*privateNetwork), uplink: "en0"}
	s.platform, s.mihomo.platform = p, p
	var active, refuse atomic.Bool
	s.opts.TunnelCall = func(_ context.Context, op string, _ TunnelTarget) error {
		switch op {
		case "stop":
			active.Store(false)
		case "start", "resume":
			if refuse.Load() {
				return fmt.Errorf("restore refused")
			}
			active.Store(true)
		case "status":
			if !active.Load() {
				return fmt.Errorf("not running")
			}
		}
		return nil
	}
	callSnapshot(t, s, "saveSettings", `[{"tunEnabled":true,"systemProxyEnabled":false}]`)
	callSnapshot(t, s, "start", "[]")
	ports := s.mihomo.Ports()
	if err := os.Remove(s.mihomo.workDir() + "/config.yaml"); err != nil {
		t.Fatal(err)
	}
	disable := func() {
		t.Helper()
		if _, err := s.Dispatch(t.Context(), "saveSettings", []byte(`[{"tunEnabled":false}]`)); err == nil {
			t.Fatal("accepted reload without rollback image")
		}
	}
	disable()
	if !s.isRunning() || !active.Load() || ports != s.mihomo.Ports() {
		t.Fatal("rejected reload did not restore original tunnel")
	}
	if snap := callSnapshot(t, s, "getSnapshot", "[]"); !snap.Features.TUNEnabled || snap.CurrentNode != "chosen" {
		t.Fatal("changed settings or node")
	}
	refuse.Store(true)
	disable()
	if s.isRunning() || active.Load() || s.mihomo.IsRunning() {
		t.Fatal("unconfirmed tunnel left running")
	}
}

type windowsHandoff struct{ *handoffNetwork }

func (windowsHandoff) PlatformName() string { return "win32" }

func TestLiveMissedTunnelHandoff(t *testing.T) {
	s, f := localDelivery(t)
	p := windowsHandoff{&handoffNetwork{privateNetwork: s.platform.(*privateNetwork), uplink: "en0"}}
	s.platform, s.mihomo.platform = p, p
	var starts atomic.Int32
	s.opts.TunnelCall = func(_ context.Context, op string, _ TunnelTarget) error {
		if op == "start" || op == "resume" {
			starts.Add(1)
		}
		return nil
	}
	callSnapshot(t, s, "saveSettings", `[{"tunEnabled":true,"systemProxyEnabled":false}]`)
	callSnapshot(t, s, "start", "[]")
	before := s.mihomo.tunnelTarget()
	emit := s.networkEvents(t.Context())
	const original = `{"uplink":"en0","route":"wifi"}`
	emit(original)
	p.uplink = "en9"
	s.recoverFailedRoute("chosen", time.Now().UnixMilli())
	var cfg struct {
		Interface string `json:"interface-name"`
	}
	if err := s.mihomo.ctrlRequest(t.Context(), http.MethodGet, "/configs", nil, &cfg); err != nil || cfg.Interface != p.uplink || s.mihomo.LoadedInterface() != p.uplink {
		t.Fatalf("after missed notice core still bound to %q: %v", cfg.Interface, err)
	}
	p.uplink = "en0"
	emit(original)
	if err := s.mihomo.ctrlRequest(t.Context(), http.MethodGet, "/configs", nil, &cfg); err != nil || cfg.Interface != p.uplink || s.mihomo.LoadedInterface() != p.uplink {
		t.Fatalf("after returning to original network core still bound to %q: %v", cfg.Interface, err)
	}
	resolutions := p.resolutions
	emit(original)
	if p.resolutions != resolutions {
		t.Fatal("unchanged notification reloaded the same configuration")
	}
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if snap.CurrentNode != "chosen" || snap.Strategy != "manual" || s.mihomo.tunnelTarget() != before || f.original.Load() != 1 || starts.Load() != 1 || p.claims.Load() != 0 {
		t.Fatalf("rebind changed route, ports, proxy or subscription: %s, %s, starts=%d", snap.CurrentNode, snap.Strategy, starts.Load())
	}
}

func TestLiveDirectTunnelMissedNotification(t *testing.T) {
	s, f := localDelivery(t)
	p := windowsHandoff{&handoffNetwork{privateNetwork: s.platform.(*privateNetwork), uplink: "en0"}}
	s.platform, s.mihomo.platform = p, p
	s.opts.TunnelCall = func(context.Context, string, TunnelTarget) error { return nil }
	callSnapshot(t, s, "saveSettings", `[{"tunEnabled":true,"systemProxyEnabled":false,"mode":"direct","dnsSystemFallback":true,"ipv6Enabled":true}]`)
	callSnapshot(t, s, "start", "[]")
	before := s.mihomo.tunnelTarget()
	p.uplink = "en9"
	emit := s.networkEvents(t.Context())
	emit(`{"uplink":"en9","route":"wifi","dns":"a"}`)
	beforeDNS := p.resolutions
	emit(`{"uplink":"en9","route":"wifi","dns":"b"}`)
	if p.resolutions != beforeDNS {
		t.Fatal("DNS-only change reloaded the tunnel")
	}
	p.uplink = "en0"
	s.lifecycleMu.Lock()
	err := s.rebindLocked(t.Context())
	s.lifecycleMu.Unlock()
	if err != nil || s.mihomo.LoadedInterface() != "en0" {
		t.Fatal("cannot simulate independent rebind", err)
	}
	p.uplink = "en9"
	emit(`{"uplink":"en9","route":"wifi","dns":"c"}`)
	var cfg map[string]any
	if err := s.mihomo.ctrlRequest(t.Context(), http.MethodGet, "/configs", nil, &cfg); err != nil || cfg["interface-name"] != "en9" || cfg["mode"] != "direct" {
		t.Fatalf("binding %v mode %v: %v", cfg["interface-name"], cfg["mode"], err)
	}
	st, err := s.CurrentSettings()
	if err != nil || st.SelectedNode != "chosen" || s.mihomo.tunnelTarget() != before || f.original.Load() != 1 {
		t.Fatal("changed node, ports or subscription", err)
	}
}

type loginNetwork struct {
	*privateNetwork
	ready   atomic.Bool
	waiting chan struct{}
}

func (*loginNetwork) PlatformName() string { return "win32" }
func (p *loginNetwork) ResolvePhysicalUplink(context.Context) (string, error) {
	if p.ready.Load() {
		return "en0", nil
	}
	select {
	case p.waiting <- struct{}{}:
	default:
	}
	return "", nil
}

func TestLiveWindowsLoginHandoff(t *testing.T) {
	for _, action := range []string{"connect", "stop", "edit"} {
		t.Run(action, func(t *testing.T) {
			s, f := localDelivery(t)
			p := &loginNetwork{privateNetwork: s.platform.(*privateNetwork), waiting: make(chan struct{}, 1)}
			s.platform, s.mihomo.platform = p, p
			callSnapshot(t, s, "saveSettings", `[{"autoConnectOnLaunch":true,"systemProxyEnabled":false}]`)
			done := make(chan error, 1)
			go func() { done <- s.AutoConnect(t.Context()) }()
			select {
			case <-p.waiting:
			case err := <-done:
				t.Fatal("did not wait", err)
			case <-time.After(2 * time.Second):
				t.Fatal("no wait")
			}
			switch action {
			case "stop":
				callSnapshot(t, s, "stop", "[]")
			case "edit":
				callSnapshot(t, s, "saveSettings", `[{"autoConnectOnLaunch":false}]`)
			}
			p.ready.Store(true)
			err := <-done
			if action == "connect" {
				if err != nil || !s.isRunning() || f.original.Load() != 1 {
					t.Fatal("launch failed", err)
				}
				f.forward(t, s)
			} else if s.isRunning() || f.original.Load() != 0 {
				t.Fatal("stale launch", err)
			}
		})
	}
}
