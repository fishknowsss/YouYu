package biz

import (
	"bytes"
	"context"
	"errors"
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

type repairTestNetwork struct {
	*privateNetwork
	failRestore atomic.Bool
}

func (p *repairTestNetwork) RestoreSystemProxy(context.Context, string) error {
	if p.failRestore.Load() {
		return errors.New("无法恢复系统代理")
	}
	return nil
}

func TestLiveRepair(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	finish := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/probe" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/stream" {
			fmt.Fprint(w, "before")
			w.(http.Flusher).Flush()
			select {
			case <-finish:
				fmt.Fprint(w, "after")
			case <-r.Context().Done():
			}
			return
		}
		requests.Add(1)
		fmt.Fprint(w, "proxies:\n  - {name: Local, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [Local]}\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(server.Close)
	s, base := realCore(t)
	p := &repairTestNetwork{privateNetwork: base}
	s.platform, s.opts.Platform = p, p
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	var failFlush atomic.Int32
	var cancelCheck atomic.Bool
	transport := s.mihomo.httpClient.Transport
	s.mihomo.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/cache/dns/flush" && failFlush.Load() > 0 {
			failFlush.Add(-1)
			return nil, errors.New("temporary flush failure")
		}
		if r.URL.RequestURI() == "/connections/summary" && cancelCheck.Swap(false) {
			s.CancelOperation("check-dns")
		}
		return transport.RoundTrip(r)
	})
	callSnapshot(t, s, "start", "[]")
	m := s.mihomo
	m.cacheMu.Lock()
	m.customDelayTargets = []string{server.URL + "/probe"}
	m.cacheMu.Unlock()
	before := m.tunnelTarget()
	proxy, _ := url.Parse(s.proxyURL())
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 5 * time.Second}
	resp, err := client.Get(server.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	chunk := make([]byte, 6)
	if _, err = io.ReadFull(resp.Body, chunk); err != nil || string(chunk) != "before" {
		t.Fatal("missing start", err)
	}
	s.recordError(errors.New("DNS 解析失败"))
	start := time.Now()
	snap := callSnapshot(t, s, "repair", "[]")
	elapsed := time.Since(start)
	failFlush.Store(1)
	callSnapshot(t, s, "repair", "[]")
	failFlush.Store(2)
	if _, err := s.Dispatch(t.Context(), "repair", nil); err == nil || failFlush.Load() != 0 {
		t.Fatal("persistent DNS failure was not confirmed and reported", err)
	}
	failFlush.Store(1)
	cancelCheck.Store(true)
	if _, err := s.Dispatch(t.Context(), "repair", []byte(`[{"requestId":"check-dns"}]`)); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled while checking the controller", err)
	}
	close(finish)
	tail, err := io.ReadAll(resp.Body)
	if err != nil || string(tail) != "after" || before != m.tunnelTarget() || requests.Load() != 1 || p.claims.Load() != 1 || snap.Diagnostics.LastError != "" {
		t.Fatal("live repair disturbed session", err, before.ProcessID, m.tunnelTarget().ProcessID, p.claims.Load())
	}
	t.Logf("DNS repair %s, stream uninterrupted, core, ports and subscription unchanged", elapsed.Round(time.Microsecond))
	s.recordError(errors.New("订阅不可用"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.Dispatch(ctx, "repair", []byte("[]")); !errors.Is(err, context.Canceled) || requests.Load() != 1 {
		t.Fatal("canceled repair changed state", err)
	}
	callSnapshot(t, s, "repair", "[]")
	if requests.Load() != 2 || before != m.tunnelTarget() {
		t.Fatal("subscription repair restarted core or skipped refresh")
	}

	// Invalidate only this test client's controller credentials. A failure of
	// the running controller triggers a restart from the accepted local copy.
	m.mu.Lock()
	m.secret = "invalid-local-fixture"
	m.mu.Unlock()
	snap = callSnapshot(t, s, "repair", "[]")
	if snap.Status != "running" || before.ProcessID == m.tunnelTarget().ProcessID || requests.Load() != 2 || p.claims.Load() != 2 {
		t.Fatal("offline restart did not recover the core")
	}
	if err := s.CloseForRepair(); err != nil {
		t.Fatal(err)
	}
	again, err := NewService(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.failRestore.Store(false)
		if err := again.Close(); err != nil {
			t.Error(err)
		}
	})
	if err = again.ResumeAfterRestart(t.Context()); err != nil || !again.isRunning() || requests.Load() != 2 || p.claims.Load() != 3 {
		t.Fatal("resume after manual relaunch", err)
	}
	if _, err = os.Stat(again.resumeFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reusable restart record", err)
	}
	p.failRestore.Store(true)
	if _, err = again.Dispatch(t.Context(), "stop", []byte("[]")); err == nil || !again.mihomo.IsRunning() {
		t.Fatal("stopped a still-owned listener")
	}
	again.checkNetworkHealth(t.Context(), true)
	if p.claims.Load() != 3 || !again.mihomo.IsRunning() {
		t.Fatal("wake changed network ownership during pending restore")
	}
	if _, err = again.Dispatch(t.Context(), "start", []byte("[]")); err == nil {
		t.Fatal("restarted over a failed restore")
	}
	p.failRestore.Store(false)
	if snap = callSnapshot(t, again, "repair", "[]"); snap.Status != "stopped" || again.isRunning() || p.claims.Load() != 3 {
		t.Fatal("repair reconnected against a prior stop")
	}
	t.Log("subscription refreshed in place, unavailable controller replaced offline, relaunch resumed once, failed stop repaired without reacquiring proxy")
}

type restartNetwork struct {
	*repairTestNetwork
	fingerprint string
	ownerLost   bool
}

func (p *restartNetwork) proxyFingerprint(context.Context) (string, error) { return p.fingerprint, nil }

func (p *restartNetwork) verifyOwnedProxy(context.Context, string, int) error {
	if p.ownerLost {
		return errors.New("用户已更改代理")
	}
	return nil
}

func TestLiveStopIntentSurvivesUpdateAndRecovery(t *testing.T) {
	t.Parallel()
	s, f := localDelivery(t)
	p := &restartNetwork{repairTestNetwork: &repairTestNetwork{privateNetwork: testPlatform()}, fingerprint: "initial"}
	s.platform, s.opts.Platform = p, p
	t.Cleanup(func() { p.failRestore.Store(false) })
	callSnapshot(t, s, "saveSettings", `[{"autoConnectOnLaunch":true},"advanced-save"]`)
	callSnapshot(t, s, "saveSettings", `[{"mode":"rule","strategy":"auto","selectedNode":null},"easy-start"]`)
	f.checkLocal(t, s)
	ctx := t.Context()
	p.failRestore.Store(true)
	if _, err := s.Dispatch(ctx, "stop", nil); err == nil || !s.mihomo.IsRunning() || s.isRunning() || s.MixedPort() != 0 {
		t.Fatal("failed stop must retain the listener only for restoration", err)
	}
	for _, tc := range []struct{ method, args string }{
		{"start", "[]"}, {"selectNode", `["first"]`}, {"saveSettings", `[{"customMixedPort":23556},"advanced-save"]`},
		{"saveSettings", `[{"allowLan":true},"advanced-save"]`}, {"saveSettings", `[{},"easy-start"]`},
		{"updateSubscription", `[null,"start"]`}, {"prepareUpdate", `["2.3.7"]`},
	} {
		if _, err := s.Dispatch(ctx, tc.method, []byte(tc.args)); err == nil {
			t.Fatalf("%s accepted during recovery", tc.method)
		}
	}
	for _, method := range []string{"prepareSleep", "resumeNetwork", "cancelUpdate"} {
		if _, err := s.Dispatch(ctx, method, nil); err != nil {
			t.Fatal(method, err)
		}
	}
	if err := s.AutoConnect(ctx); err != nil || s.isRunning() || p.claims.Load() != 1 {
		t.Fatal("reacquired while recovering", err)
	}
	p.failRestore.Store(false)
	if snap := callSnapshot(t, s, "stop", "[]"); snap.Status != "stopped" || snap.Diagnostics.LastError != "" || s.mihomo.IsRunning() {
		t.Fatal("retry failed", snap.Diagnostics.LastError)
	}
	if err := s.prepareUpdate(ctx, "2.3.7"); err != nil {
		t.Fatal(err)
	}
	s = reopenDelivery(t, s)
	if err := s.ResumeAfterRestart(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.AutoConnect(ctx); err != nil || s.isRunning() {
		t.Fatal("stopped update reconnected", err)
	}
	callSnapshot(t, s, "start", "[]")
	f.checkLocal(t, s)
	for _, changedBefore := range []bool{false, true} {
		p.ownerLost = changedBefore
		if err := s.prepareUpdate(ctx, "2.3.7"); err != nil {
			t.Fatal(err)
		}
		p.fingerprint = "changed"
		err := s.cancelUpdate(ctx)
		if (!changedBefore && err == nil) || s.isRunning() {
			t.Fatal("overwrote a manual proxy change on cancel", err)
		}
		p.ownerLost = false
		callSnapshot(t, s, "start", "[]")
	}
	if err := s.CloseForRepair(); err != nil {
		t.Fatal(err)
	}
	p.fingerprint = "new proxy after quit"
	s = reopenDelivery(t, s)
	if err := s.ResumeAfterRestart(ctx); err == nil || s.isRunning() {
		t.Fatal("overwrote a manual proxy change after relaunch", err)
	}
}

func TestTunnelCompensationRetry(t *testing.T) {
	s, _ := subscriptionService(t, "https://example.invalid/list")
	fail := true
	s.opts.TunnelCall = func(ctx context.Context, op string, _ TunnelTarget) error {
		if op == "start" || fail || ctx.Err() != nil {
			return errors.New("helper interrupted")
		}
		return nil
	}
	if err := s.changeTunnel(t.Context(), true); err == nil || !s.tunnelActive || s.checkMutation() == nil {
		t.Fatal("lost uncertain tunnel after compensation failure")
	}
	fail = false
	if snap := callSnapshot(t, s, "stop", "[]"); snap.Status != "stopped" || s.tunnelActive || s.checkMutation() != nil {
		t.Fatal("could not stop pending tunnel")
	}
}

func TestLiveFailedCancelThenManualStop(t *testing.T) {
	t.Parallel()
	s, _ := localDelivery(t)
	callSnapshot(t, s, "start", "[]")
	if err := s.prepareUpdate(t.Context(), "2.3.7"); err != nil {
		t.Fatal(err)
	}
	path := s.resumeFile
	s.resumeFile = t.TempDir()
	if err := os.WriteFile(s.resumeFile+"/busy", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.cancelUpdate(t.Context()); err == nil || s.isRunning() {
		t.Fatal("could not remove journal but resumed", err)
	}
	s.resumeFile = path
	callSnapshot(t, s, "stop", "[]")
	if err := s.cancelUpdate(t.Context()); err != nil || s.isRunning() {
		t.Fatal("cancellation forgot later stop", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("stale update intent after explicit stop", err)
	}
	s = reopenDelivery(t, s)
	if err := s.ResumeAfterRestart(t.Context()); err != nil || s.isRunning() {
		t.Fatal("restored a canceled update", err)
	}
}

type changedDuringRestart struct {
	*restartNetwork
	attempts int
}

func (p *changedDuringRestart) resumeSystemProxy(ctx context.Context, path string, port int) error {
	p.attempts++
	p.fingerprint = "changed by user"
	if ctx.Value(proxyFingerprintKey{}) != p.fingerprint {
		return errors.New("用户已更改代理")
	}
	return p.EnableSystemProxy(ctx, path, port)
}

func TestLivePortRestartRespectsManualChange(t *testing.T) {
	// Keep parallel cores out of the handoff from the test sockets to the restarted core.
	s, _ := localDelivery(t)
	p := &changedDuringRestart{restartNetwork: &restartNetwork{repairTestNetwork: &repairTestNetwork{privateNetwork: testPlatform()}, fingerprint: "original"}}
	s.platform, s.opts.Platform = p, p
	callSnapshot(t, s, "start", "[]")
	port, release := bindTestPortPair(t, net.IPv4(127, 0, 0, 1), s.MixedPort())
	args := []byte(fmt.Sprintf(`[{"customMixedPort":%d},"advanced-save"]`, port))
	release()
	if _, err := s.Dispatch(t.Context(), "saveSettings", args); err == nil || p.attempts != 1 || p.claims.Load() != 1 || s.isRunning() || s.mihomo.IsRunning() {
		t.Fatal("port restart or rollback reclaimed changed settings", err, p.attempts, p.claims.Load())
	}
	if st, err := s.CurrentSettings(); err != nil || st.CustomMixedPort != 0 {
		t.Fatal("port change was committed", err)
	}
}

func TestLiveRetryStopJournal(t *testing.T) {
	t.Parallel()
	for _, exit := range []string{"repair", "stop", "close"} {
		t.Run(exit, func(t *testing.T) {
			s, _ := localDelivery(t)
			ctx := t.Context()
			callSnapshot(t, s, "start", "[]")
			if err := s.prepareUpdate(ctx, "2.3.7"); err != nil {
				t.Fatal(err)
			}
			s = reopenDelivery(t, s)
			// A non-empty directory fails removal even on Windows and as root.
			path := s.resumeFile
			s.resumeFile = t.TempDir()
			if err := os.WriteFile(s.resumeFile+"/busy", nil, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Dispatch(ctx, "stop", nil); err == nil || !s.recoveryNeeded {
				t.Fatal("stop lost failed cleanup", err)
			}
			if _, err := s.Dispatch(ctx, "repair", nil); err == nil || !s.recoveryNeeded {
				t.Error("repair declared success with blocked record", err)
			}
			for _, event := range []string{"prepareSleep", "resumeNetwork", "cancelUpdate"} {
				if _, err := s.Execute(ctx, event, nil); err != nil || !s.recoveryNeeded || s.isRunning() {
					t.Fatalf("%s lost pending cleanup: %v", event, err)
				}
			}
			if err := s.Close(); err == nil || s.closing.Load() || !s.recoveryNeeded {
				t.Fatal("close forgot cleanup or blocked retry", err)
			}
			s.resumeFile = path
			if exit != "close" {
				if snap := callSnapshot(t, s, exit, "[]"); snap.Status != "stopped" || s.recoveryNeeded {
					t.Fatal("could not finish stop")
				}
			}
			s = reopenDelivery(t, s)
			if s.restartPending {
				t.Fatal("stale journal survived successful cleanup")
			}
			if err := s.ResumeAfterRestart(ctx); err != nil || s.isRunning() {
				t.Fatal("reconnected after repaired stop", err)
			}
		})
	}
}

func TestLiveRestartRecordOwnership(t *testing.T) {
	t.Parallel()
	s, _ := localDelivery(t)
	ctx := t.Context()
	callSnapshot(t, s, "start", "[]")
	if err := s.prepareUpdate(ctx, "2.3.7"); err != nil {
		t.Fatal(err)
	}
	// A late first-window callback belongs to the old launch.
	if err := s.ResumeAfterRestart(ctx); err != nil {
		t.Error("late mount consumed outgoing restart", err)
	}
	if r, err := s.readRestartRecord(); err != nil || r == nil || r.StayStopped {
		t.Fatal("outgoing record lost", err)
	}
	s = reopenDelivery(t, s)
	if err := s.ResumeAfterRestart(ctx); err != nil || !s.isRunning() {
		t.Fatal("incoming record not restored", err)
	}
	if err := s.prepareUpdate(ctx, "2.3.8"); err != nil {
		t.Fatal(err)
	}
	if err := s.ResumeAfterRestart(ctx); err != nil {
		t.Error("duplicate mount consumed new restart", err)
	}
	if err := s.cancelUpdate(ctx); err != nil || !s.isRunning() {
		t.Fatal("cancel did not restore connection", err)
	}
}

func TestLiveCanceledUpdateKeepsConnection(t *testing.T) {
	t.Parallel()
	s, _ := localDelivery(t)
	callSnapshot(t, s, "start", "[]")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.prepareUpdate(ctx, "2.3.7"); !errors.Is(err, context.Canceled) || !s.isRunning() || s.updateResume != nil || s.installing {
		t.Fatal("canceled update changed running connection", err)
	}
}

type updateGate struct {
	*restartNetwork
	checking, proceed chan struct{}
}

func (p *updateGate) verifyOwnedProxy(ctx context.Context, _ string, _ int) error {
	close(p.checking)
	select {
	case <-p.proceed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestLiveStopWhileCheckingUpdateOwnership(t *testing.T) {
	t.Parallel()
	s, _ := localDelivery(t)
	gate := &updateGate{restartNetwork: &restartNetwork{repairTestNetwork: &repairTestNetwork{privateNetwork: testPlatform()}, fingerprint: "local"}, checking: make(chan struct{}), proceed: make(chan struct{})}
	s.platform, s.opts.Platform = gate, gate
	callSnapshot(t, s, "saveSettings", `[{"autoConnectOnLaunch":true},"advanced-save"]`)
	callSnapshot(t, s, "start", "[]")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	prepared := make(chan error, 1)
	go func() { prepared <- s.prepareUpdate(ctx, "2.3.7") }()
	select {
	case <-gate.checking:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	stopped := make(chan error, 1)
	go func() { _, err := s.Execute(ctx, "stop", nil); stopped <- err }()
	for !s.stopRequested.Load() && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	close(gate.proceed)
	if err := errors.Join(<-prepared, <-stopped, ctx.Err()); err != nil {
		t.Fatal(err)
	}
	s = reopenDelivery(t, s)
	if err := s.AutoConnect(ctx); err != nil || s.isRunning() {
		t.Fatal("launch ignored the concurrent stop", err)
	}
}

func TestLiveUpgradeSubscriptionAndRepair(t *testing.T) {
	t.Parallel()
	var unauthorized atomic.Bool
	const body = `proxies:
  - {name: " Japan Osaka ", type: direct}
  - {name: "香港", type: direct}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [" Japan Osaka ", "香港"]}
rules: ["MATCH,节点选择"]
`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unauthorized.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	s, platform := realCore(t)
	seedLocalRulesets(t, s)
	st := defaultSettings()
	st.LocalSubscriptionURL = srv.URL
	st.RuleProfile = "ruleset"
	st.DNSEnhanced = false
	st.SystemProxyEnabled = false
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "updateSubscription", "[]")
	snap := callSnapshot(t, s, "start", "[]")
	target := s.mihomo.tunnelTarget()
	if snap.Features.DNSEnhanced || !OwnsTunnelTarget(target) {
		t.Fatalf("missing real DNS listener: %+v", target)
	}
	cfg, err := os.ReadFile(filepath.Join(s.mihomo.workDir(), "config.yaml"))
	if err != nil || !bytes.Contains(cfg, []byte(aiFallbackGroupName)) {
		t.Fatal("AI fallback missing", err)
	}
	for _, enhanced := range []bool{true, false} {
		snap = callSnapshot(t, s, "saveSettings", fmt.Sprintf(`[{"dnsEnhanced":%t},"advanced-save"]`, enhanced))
		if snap.Features.DNSEnhanced != enhanced || s.mihomo.tunnelTarget() != target || !OwnsTunnelTarget(target) {
			t.Fatal("hot switch lost listeners")
		}
	}
	callSnapshot(t, s, "selectNode", `[" Japan Osaka "]`)
	callSnapshot(t, s, "toggleFavoriteNode", `[" Japan Osaka "]`)
	stopped := callSnapshot(t, s, "stop", "[]")
	if stopped.CurrentNode != " Japan Osaka " || len(stopped.FavoriteNodes) != 1 || stopped.FavoriteNodes[0] != " Japan Osaka " {
		t.Fatalf("lost exact identity %q %+v", stopped.CurrentNode, stopped.FavoriteNodes)
	}
	restarted := callSnapshot(t, s, "start", "[]")
	if restarted.CurrentNode != " Japan Osaka " {
		t.Fatalf("lost selection on restart %q", restarted.CurrentNode)
	}
	callSnapshot(t, s, "stop", "[]")
	unauthorized.Store(true)
	s.recordError(errors.New("订阅请求失败 HTTP 401"))
	if ClassifyDiagnosticIssue("订阅请求失败 HTTP 401") != "subscription" {
		t.Fatal("wrong classification")
	}
	if _, err = s.Dispatch(t.Context(), "repair", []byte(`[{"requestId":"repair-401"}]`)); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal("repair masked refusal", err)
	}
	r := s.repairProgress()
	if s.isRunning() || platform.claims.Load() != 0 || r.RequestID != "repair-401" || !strings.Contains(r.Summary, "401") || !strings.Contains(strings.Join(r.Checks, " "), "未覆盖缓存") {
		t.Fatalf("unexpected repair: %+v", r)
	}
	cache, err := os.ReadFile(filepath.Join(s.mihomo.workDir(), subscriptionCacheName(srv.URL)))
	if err != nil || string(cache) != body {
		t.Fatal("lost last accepted subscription", err)
	}
	unauthorized.Store(false)
	snap = callSnapshot(t, s, "repair", "[]")
	if snap.Status == "running" || snap.Diagnostics.LastError != "" || snap.Diagnostics.Repair == nil || snap.Diagnostics.ErrorCount == 0 {
		t.Fatalf("did not separate history and active error: %+v", snap.Diagnostics)
	}
}
