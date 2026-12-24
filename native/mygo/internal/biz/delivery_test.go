package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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
	s, _ := realCore(t, f.server.URL)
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
	if snap.CloudEnabled || snap.RemoteConfigReady || snap.SubscriptionURL != f.server.URL+"/good" || snap.Status != "running" || snap.Mode != "global" || snap.Strategy != "manual" || snap.CurrentNode != "chosen" {
		t.Fatalf("original local session not preserved: enabled=%v ready=%v status=%s mode=%s strategy=%s node=%s", snap.CloudEnabled, snap.RemoteConfigReady, snap.Status, snap.Mode, snap.Strategy, snap.CurrentNode)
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

func (f *deliveryFixture) account(t *testing.T, s *Service, path string) {
	t.Helper()
	c, err := s.newCloudSession()
	if err != nil {
		t.Fatal(err)
	}
	defer c.cancel()
	if _, err = c.account.ActivateIdentity(TrafficIdentity{UserID: "u", DeviceID: "d", Name: "fixture"}, ActivationTotals{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if path != "" {
		cache := remoteConfigCache{SchemaVersion: 1, Identity: remoteConfigIdentity{UserID: "u", DeviceID: "d"}, Config: RemoteControlConfig{Enabled: true, Version: 1, RuleProfile: "subscription", SubscriptionURL: f.server.URL + path}}
		if err = c.remote.commit(&cache); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLiveCloudEnableRollback(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{"/missing", "/bad"} {
		t.Run(suffix[1:], func(t *testing.T) {
			s, f := localDelivery(t)
			f.account(t, s, suffix)
			callSnapshot(t, s, "start", "[]")
			prior := s.mihomo.tunnelTarget()
			_, err := s.Dispatch(t.Context(), "setCloudEnabled", []byte("[true]"))
			if err == nil || !strings.Contains(err.Error(), "云服务启用失败") {
				t.Error("reported cloud opt-in success despite unusable subscription", err)
			}
			attempts := f.managed.Load() + f.bad.Load()
			if attempts == 0 {
				t.Fatal("failed opt-in did not attempt cloud subscription")
			}
			if s.mihomo.tunnelTarget() != prior {
				t.Error("lost the working listener")
			}
			raw, e := os.ReadFile(filepath.Join(s.opts.DataDir, "cloud.json"))
			var pref cloudPreference
			if !os.IsNotExist(e) && (e != nil || json.Unmarshal(raw, &pref) != nil || pref.Enabled) {
				t.Error("opt-in persisted before acceptance")
			}
			f.checkLocal(t, s)
			s = reopenDelivery(t, s)
			callSnapshot(t, s, "start", "[]")
			f.checkLocal(t, s)
			if f.managed.Load()+f.bad.Load() != attempts || f.configs.Load() != 0 {
				t.Fatal("unexpected network access after failed opt-in")
			}
		})
	}
}

func TestLiveCloudUnavailableLocalChoice(t *testing.T) {
	t.Parallel()
	s, f := localDelivery(t)
	f.account(t, s, "")
	callSnapshot(t, s, "setCloudEnabled", "[true]")
	_, err := s.Dispatch(t.Context(), "start", []byte("[]"))
	if err == nil || !strings.Contains(err.Error(), "停用云服务") {
		t.Errorf("no actionable opt-out path: %v", err)
	}
	if s.isRunning() || s.cloud.Load() == nil || f.original.Load() != 0 || f.configs.Load() == 0 {
		t.Fatal("local fallback without consent or config not attempted")
	}
	calls := f.configs.Load()
	callSnapshot(t, s, "setCloudEnabled", "[false]")
	callSnapshot(t, s, "start", "[]")
	f.checkLocal(t, s)
	if f.configs.Load() != calls {
		t.Fatal("cloud request after opt-out")
	}
}

func TestLiveMissingManagedPolicy(t *testing.T) {
	t.Parallel()
	t.Run("inactive account cannot replace a running connection without a policy", func(t *testing.T) {
		s, f := localDelivery(t)
		f.account(t, s, "")
		callSnapshot(t, s, "start", "[]")
		if _, err := s.Dispatch(t.Context(), "setCloudEnabled", []byte("[true]")); err == nil || !strings.Contains(err.Error(), "未启用云服务") {
			t.Fatal("silent consent without policy", err)
		}
		f.checkLocal(t, s)
	})
	t.Run("registration does not inherit the previous connection", func(t *testing.T) {
		s, f := localDelivery(t)
		callSnapshot(t, s, "start", "[]")
		callSnapshot(t, s, "setCloudEnabled", "[true]")
		if _, err := s.Dispatch(t.Context(), "registerTrafficIdentity", []byte(`[{"name":"fixture","passphrase":"test-only"}]`)); err == nil || !strings.Contains(err.Error(), "停用云服务") {
			t.Fatal("missing local choice", err)
		}
		snap := callSnapshot(t, s, "getSnapshot", "[]")
		if snap.TrafficIdentity == nil || snap.Status == "running" || !snap.CloudEnabled || snap.RemoteConfigReady {
			t.Fatal("unknown policy silently inherited local rules or erased the binding")
		}
		callSnapshot(t, s, "setCloudEnabled", "[false]")
		callSnapshot(t, s, "start", "[]")
		f.checkLocal(t, s)
	})
}

func TestLiveOptInCancellation(t *testing.T) {
	t.Parallel()
	s, f := localDelivery(t)
	f.account(t, s, "/waiting")
	callSnapshot(t, s, "start", "[]")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	complete := make(chan error, 1)
	go func() { _, err := s.Dispatch(ctx, "setCloudEnabled", []byte("[true]")); complete <- err }()
	select {
	case <-f.waiting:
	case <-time.After(2 * time.Second):
		t.Fatal("activation never requested subscription")
	}
	f.checkLocal(t, s)
	off := make(chan error, 1)
	go func() { _, err := s.Dispatch(t.Context(), "setCloudEnabled", []byte("[false]")); off <- err }()
	select {
	case err := <-complete:
		if err == nil {
			t.Fatal("revoked opt-in succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("opt-out did not interrupt the transfer")
	}
	if err := <-off; err != nil {
		t.Fatal(err)
	}
	f.checkLocal(t, s)
}
