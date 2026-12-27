package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type launchCounter struct {
	PlatformAdapter
	launches atomic.Int32
}

func (p *launchCounter) StartChildProcess(cmd *exec.Cmd) (func(), error) {
	p.launches.Add(1)
	return p.PlatformAdapter.StartChildProcess(cmd)
}

func TestLiveBootAdmission(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			fmt.Fprint(w, "proxies: [{name: valid, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [valid]}]\nrules: [\"MATCH,节点选择\"]\n")
		} else {
			fmt.Fprint(w, "proxies: [{name: private-rejection-text, type: unsupported}]\n")
		}
	}))
	t.Cleanup(server.Close)
	s, p := realCore(t, server.URL)
	counter := &launchCounter{PlatformAdapter: s.mihomo.platform}
	s.mihomo.platform = counter
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Mode, st.DNSEnhanced = server.URL+"/first", "subscription", "rule", true
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	m := s.mihomo
	callSnapshot(t, s, "start", "[]")
	if counter.launches.Load() != 1 || p.claims.Load() != 1 {
		t.Fatal("cold start used a separate validator")
	}
	callSnapshot(t, s, "stop", "[]")
	callSnapshot(t, s, "setMode", `["direct"]`)
	callSnapshot(t, s, "start", "[]")
	config := filepath.Join(m.workDir(), "config.yaml")
	active, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var runtime struct {
		Mode       string
		Mixed      int    `json:"mixed-port"`
		Controller string `json:"external-controller"`
		DNS        struct{ Listen string }
	}
	ports := m.Ports()
	if err := json.Unmarshal(active, &runtime); err != nil || runtime.Mode != "direct" ||
		runtime.Mixed != ports.MixedPort || runtime.Controller != fmt.Sprintf("127.0.0.1:%d", ports.ControllerPort) ||
		runtime.DNS.Listen != fmt.Sprintf("127.0.0.1:%d", ports.DNSPort) {
		t.Fatal("reconnect did not apply new runtime options", err)
	}
	if counter.launches.Load() != 2 || requests.Load() != 1 {
		t.Fatal("reconnect redownloaded a current subscription")
	}
	callSnapshot(t, s, "stop", "[]")
	// Even a syntactically valid, same-size replacement must not be used
	// if the next download fails. Rebuild from the accepted subscription.
	modified := bytes.ReplaceAll(active, []byte(`"valid"`), []byte(`"other"`))
	if bytes.Equal(modified, active) || os.WriteFile(config, modified, 0600) != nil {
		t.Fatal("did not replace the policy")
	}
	m.mu.Lock()
	m.lastFetchedAt = time.Now().Add(-25 * time.Hour)
	m.mu.Unlock()
	snap := callSnapshot(t, s, "start", "[]")
	if snap.CurrentNode != "valid" || requests.Load() != 2 || p.claims.Load() != 3 || counter.launches.Load() != 4 {
		t.Fatalf("fallback did not restore accepted bytes: attempts %d, launches %d, claims %d", requests.Load(), counter.launches.Load(), p.claims.Load())
	}
	callSnapshot(t, s, "stop", "[]")
	good, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	// A new launch can change ports and credentials, but not the accepted routing policy.
	var online, recovered map[string]any
	if json.Unmarshal(active, &online) != nil || json.Unmarshal(good, &recovered) != nil {
		t.Fatal("cannot compare the accepted and recovered configurations")
	}
	for _, key := range []string{"proxies", "proxy-groups", "rules"} {
		if online[key] == nil || !reflect.DeepEqual(online[key], recovered[key]) {
			t.Errorf("cached fallback changed %s", key)
		}
	}
	st.LocalSubscriptionURL = server.URL + "/new"
	if err = s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Dispatch(t.Context(), "start", []byte("[]")); !errors.Is(err, errRejectedConfig) {
		t.Fatalf("unexpected failure: %v", err)
	}
	raw, err := os.ReadFile(config)
	if err != nil || !bytes.Equal(good, raw) || requests.Load() != 3 || p.claims.Load() != 3 || counter.launches.Load() != 5 || m.IsRunning() || m.Ports().ControllerPort != 0 {
		t.Fatal("rejected startup replaced a previous config or claimed a listener")
	}
	for _, line := range s.logs.GetLogs(200) {
		if strings.Contains(line, "private-rejection-text") {
			t.Fatal("kernel rejected untrusted config into logs")
		}
	}
}

type canceledClaim struct {
	PlatformAdapter
	cancel   context.CancelFunc
	restored bool
}

func (p *canceledClaim) EnableSystemProxy(context.Context, string, int) error { p.cancel(); return nil }
func (p *canceledClaim) RestoreSystemProxy(context.Context, string) error {
	p.restored = true
	return nil
}

func TestLiveEasyStart(t *testing.T) {
	t.Parallel()
	var gets atomic.Int32
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		fmt.Fprint(w, "proxies: [{name: local, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [local]}]\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(sub.Close)
	s, _ := realCore(t, sub.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.SubscriptionRefreshIntervalHours = sub.URL+"/sub", "subscription", 0
	st.Mode, st.Strategy, st.SelectedNode = "global", "manual", "local"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	args := `[{"mode":"rule","strategy":"auto","selectedNode":null},"easy-start",{"requestId":"easy-start-test"}]`
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	original := s.platform
	platform := &canceledClaim{PlatformAdapter: original, cancel: cancel}
	s.platform = platform
	_, err := s.Dispatch(ctx, "saveSettings", []byte(args))
	if !errors.Is(err, context.Canceled) || s.isRunning() || s.mihomo.IsRunning() || !platform.restored {
		t.Fatal("cancellation during proxy acquisition left a live service", err)
	}
	stored, readErr := NewSettingsStore(s.opts.DataDir).Read()
	if readErr != nil || stored.Mode != "global" || stored.Strategy != "manual" || stored.SelectedNode != "local" {
		t.Fatal("canceled start persisted automatic selection", readErr)
	}
	s.platform = original
	snap := callSnapshot(t, s, "saveSettings", args)
	stored, readErr = NewSettingsStore(s.opts.DataDir).Read()
	if readErr != nil || stored.Mode != "global" || stored.Strategy != "manual" || stored.SelectedNode != "local" || snap.Mode != stored.Mode || snap.Strategy != stored.Strategy {
		t.Fatal("compact start replaced the manual route", readErr)
	}
	if snap.Status != "running" || snap.CurrentNode != "local" || snap.Features.SubscriptionRefreshIntervalHours != 0 || gets.Load() != 1 {
		t.Fatal("easy start did not supply final state", snap.Status, snap.CurrentNode, gets.Load())
	}
}

func TestLiveConnectAndRefresh(t *testing.T) {
	t.Parallel()
	var gets atomic.Int32
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := gets.Add(1)
		if n == 3 {
			http.Error(w, "unavailable", 503)
			return
		}
		fmt.Fprintf(w, "proxies: [{name: local-%d, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [local-%d]}]\nrules: [\"MATCH,节点选择\"]\n", n, n)
	}))
	t.Cleanup(sub.Close)
	s, p := realCore(t, sub.URL)
	counter := &launchCounter{PlatformAdapter: s.mihomo.platform}
	s.mihomo.platform = counter
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = sub.URL, "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	stopped := callSnapshot(t, s, "stop", "[]")
	n := counter.launches.Load()
	const args = `[{"requestId":"user-explicit"},"start"]`
	connected := callSnapshot(t, s, "updateSubscription", args)
	if connected.Status != "running" || connected.CurrentNode != "local-2" || gets.Load() != 2 || counter.launches.Load() != n+1 || connected.SubscriptionRevision <= stopped.SubscriptionRevision {
		t.Fatal("explicit refresh failed to make one fresh connection", connected.CurrentNode, gets.Load(), counter.launches.Load()-n)
	}
	callSnapshot(t, s, "stop", "[]")
	claims := p.claims.Load()
	if _, err := s.Dispatch(t.Context(), "updateSubscription", []byte(args)); err == nil || s.isRunning() || gets.Load() != 3 || p.claims.Load() != claims {
		t.Fatal("failed explicit refresh silently connected with stale data", err)
	}
}

func TestLiveStoppedRefresh(t *testing.T) {
	t.Parallel()
	var gets atomic.Int32
	var invalid atomic.Bool
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		if invalid.Load() {
			fmt.Fprint(w, "proxies: [{name: broken, type: unsupported}]\n")
			return
		}
		fmt.Fprint(w, "proxies: [{name: accepted, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [accepted]}]\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(sub.Close)
	s, p := realCore(t, sub.URL)
	m := s.mihomo
	counter := &launchCounter{PlatformAdapter: m.platform}
	m.platform = counter
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = sub.URL, "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	refresh := func() { t.Helper(); callSnapshot(t, s, "updateSubscription", "[]") }
	refresh()
	cache := filepath.Join(m.workDir(), subscriptionCacheName(sub.URL))
	file, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	refresh()
	same, err := os.Stat(cache)
	if err != nil || !os.SameFile(file, same) || counter.launches.Load() != 1 || gets.Load() != 2 {
		t.Fatal("unchanged refresh skipped the server, replaced the file or relaunched a validator")
	}
	st.SnifferEnabled = !st.SnifferEnabled
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	refresh()
	if counter.launches.Load() != 2 {
		t.Fatal("changed settings must be validated")
	}
	invalid.Store(true)
	if _, err := s.Dispatch(t.Context(), "updateSubscription", []byte("[]")); !errors.Is(err, errRejectedConfig) {
		t.Fatal("invalid revision was accepted", err)
	}
	invalid.Store(false)
	refresh()
	if counter.launches.Load() != 3 || gets.Load() != 5 || p.claims.Load() != 0 || m.IsRunning() {
		t.Fatal("rejected content displaced previous stage")
	}
	raw, err := os.ReadFile(cache)
	if err != nil || !bytes.Contains(raw, []byte("accepted")) {
		t.Fatal("lost valid subscription")
	}
	if err = os.WriteFile(cache, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	refresh()
	saved, err := os.ReadFile(cache)
	if err != nil || !bytes.Equal(raw, saved) {
		t.Fatal("fresh accepted response did not repair cache")
	}
	// Reusing a staged response must never authorize a new process.
	m.binaryPath = filepath.Join(t.TempDir(), "untrusted")
	if err = os.WriteFile(m.binaryPath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"updateSubscription", "start"} {
		if _, err = s.Dispatch(t.Context(), op, []byte("[]")); err == nil || !strings.Contains(err.Error(), "内核校验失败") {
			t.Fatalf("%s: %v", op, err)
		}
	}
	if counter.launches.Load() != 3 || gets.Load() != 6 || p.claims.Load() != 0 {
		t.Fatal("launched or contacted source with modified executable")
	}
}

func TestLiveRefreshLeavesControlsAvailable(t *testing.T) {
	t.Parallel()
	const tag = `"first"`
	saved, superseded := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	started, release, canceled := make(chan struct{}, 2), make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch requests.Add(1) {
		case 1:
			w.Header().Set("ETag", tag)
		case 2:
			if r.Header.Get("If-None-Match") != tag {
				t.Error("lost conditional refresh")
			}
			started <- struct{}{}
			select {
			case <-release:
				w.WriteHeader(http.StatusNotModified)
			case <-r.Context().Done():
			}
			return
		case 3:
			started <- struct{}{}
			<-r.Context().Done()
			close(canceled)
			return
		case 5:
			started <- struct{}{}
			select {
			case <-saved:
			case <-r.Context().Done():
				return
			}
		case 6:
			started <- struct{}{}
			<-r.Context().Done()
			close(superseded)
			return
		}
		name := "local"
		if r.URL.Path == "/new" {
			name = "next"
		}
		fmt.Fprintf(w, "proxies: [{name: %s, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [%s]}]\nrules: [\"MATCH,节点选择\"]\n", name, name)
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t, server.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Mode = server.URL+"/sub", "subscription", "rule"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	send := func(method, input string) <-chan error {
		done := make(chan error, 1)
		go func() { _, err := s.Dispatch(t.Context(), method, []byte(input)); done <- err }()
		return done
	}
	channelClosed := func(ch <-chan struct{}) bool {
		select {
		case <-ch:
			return true
		default:
			return false
		}
	}
	wait := func(action string, done <-chan error, want error) {
		t.Helper()
		select {
		case err := <-done:
			if !errors.Is(err, want) {
				t.Fatal(action, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s exceeded 1s (requests=%d, old GET canceled=%t, older save canceled=%t)",
				action, requests.Load(), channelClosed(canceled), channelClosed(superseded))
		}
	}
	await := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatal("GET did not start or cancel")
		}
	}
	fetch := send("updateSubscription", "[]")
	await(started)
	start := time.Now()
	wait("mode change", send("setMode", `["direct"]`), nil)
	t.Log("local mode changed in", time.Since(start))
	probe, _, stop := s.mihomo.probeSession(t.Context())
	defer stop()
	close(release)
	wait("refresh", fetch, nil)
	if probe.Err() != nil {
		t.Fatal("same subscription needlessly reset measurements after mode change")
	}
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if snap.Mode != "direct" || snap.CurrentNode != "local" || requests.Load() != 2 {
		t.Fatal("refresh reverted mode, selection or fetched twice", snap.Mode, snap.CurrentNode, requests.Load())
	}

	fetch = send("updateSubscription", "[]")
	await(started)
	wait("replace source", send("saveSettings", fmt.Sprintf(`[{"subscriptionUrl":%q},"advanced-save"]`, server.URL+"/new")), nil)
	wait("obsolete refresh", fetch, context.Canceled)
	await(canceled)
	if snap = callSnapshot(t, s, "getSnapshot", "[]"); snap.CurrentNode != "next" || snap.Mode != "direct" || requests.Load() != 4 {
		t.Fatal("stale refresh overwrote the new subscription", snap.CurrentNode, snap.Mode, requests.Load())
	}

	save := func(path string) <-chan error {
		return send("saveSettings", fmt.Sprintf(`[{"subscriptionUrl":%q},"advanced-save"]`, server.URL+path))
	}
	change := save("/other")
	await(started)
	start = time.Now()
	wait("mode during save", send("setMode", `["rule"]`), nil)
	t.Log("mode changed while replacing subscription in", time.Since(start))
	if snap = callSnapshot(t, s, "getSnapshot", "[]"); snap.CurrentNode != "next" || snap.SubscriptionURL != server.URL+"/new" {
		t.Fatal("published unaccepted subscription")
	}
	close(saved)
	wait("apply new source", change, nil)
	if snap = callSnapshot(t, s, "getSnapshot", "[]"); snap.Mode != "rule" || snap.CurrentNode != "local" || requests.Load() != 5 {
		t.Fatal("save lost a newer mode or repeated the download", snap.Mode, snap.CurrentNode, requests.Load())
	}
	change = save("/slow")
	await(started)
	wait("newer save", save("/new"), nil)
	wait("obsolete save", change, context.Canceled)
	await(superseded)
	if snap = callSnapshot(t, s, "getSnapshot", "[]"); snap.SubscriptionURL != server.URL+"/new" || snap.CurrentNode != "next" || requests.Load() != 7 {
		t.Fatal("stale save overwrote the new subscription")
	}
}

func TestLiveConditionalRefresh(t *testing.T) {
	t.Parallel()
	const tag = `"accepted"`
	var bodies, conditional, providers atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/nodes":
			n := providers.Add(1)
			// A listening controller is not yet ready for user traffic. Keep
			// the first provider in flight while the host checks its ports.
			if n == 1 {
				time.Sleep(250 * time.Millisecond)
			}
			fmt.Fprintln(w, "proxies:\n  - {name: first, type: direct}")
			if n > 1 {
				fmt.Fprintln(w, "  - {name: second, type: direct}")
			}
		case "/sub":
			if r.Header.Get("If-None-Match") == tag {
				conditional.Add(1)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			bodies.Add(1)
			w.Header().Set("ETag", tag)
			fmt.Fprintf(w, `proxy-providers:
  remote:
    type: http
    url: http://%s/nodes
    path: ./nodes.yaml
proxy-groups:
  - {name: 节点选择, type: select, use: [remote]}
rules: ["MATCH,节点选择"]
`, r.Host)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t, server.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Strategy, st.SelectedNode = server.URL+"/sub", "subscription", "manual", "first"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	if len(snap.Nodes) != 1 || snap.CurrentNode != "first" {
		t.Fatal("missing provider or selection", len(snap.Nodes), snap.CurrentNode)
	}
	original := s.mihomo.tunnelTarget()
	for i := 0; i < 2; i++ {
		snap = callSnapshot(t, s, "updateSubscription", "[]")
		if len(snap.Nodes) != 2 || snap.CurrentNode != "first" {
			t.Fatal("unchanged outer body hid a provider change", len(snap.Nodes), snap.CurrentNode)
		}
	}
	if bodies.Load() != 1 || conditional.Load() != 2 || providers.Load() != 3 || s.mihomo.tunnelTarget() != original {
		t.Fatalf("bodies=%d conditional=%d lists=%d", bodies.Load(), conditional.Load(), providers.Load())
	}
	path := filepath.Join(s.mihomo.workDir(), subscriptionCacheName(st.LocalSubscriptionURL))
	if err := os.WriteFile(path, []byte("altered"), 0600); err != nil {
		t.Fatal(err)
	}
	snap = callSnapshot(t, s, "updateSubscription", "[]")
	if len(snap.Nodes) != 2 || conditional.Load() != 2 || bodies.Load() != 2 || s.mihomo.tunnelTarget() != original {
		t.Fatal("altered cache used for conditional request")
	}
	callSnapshot(t, s, "stop", "[]")
	if err := os.WriteFile(path, []byte("proxies: [{name: changed, type: direct}]\nrules: [\"MATCH,changed\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	snap = callSnapshot(t, s, "start", "[]")
	if bodies.Load() != 3 || snap.CurrentNode != "first" {
		t.Fatal("reconnected using a modified local cache")
	}
}

func BenchmarkLiveSubscription(b *testing.B) {
	var downloads, revision atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		downloads.Add(1)
		n := revision.Load()
		fmt.Fprintf(w, "proxies: [{name: node-%d, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [node-%d]}]\nrules: [\"MATCH,节点选择\"]\n", n, n)
	}))
	b.Cleanup(server.Close)
	s, _ := realCore(b, server.URL)
	counter := &launchCounter{PlatformAdapter: s.mihomo.platform}
	s.mihomo.platform = counter
	st := defaultSettings()
	st.RuleProfile = "subscription"
	save := func() {
		st.LocalSubscriptionURL = fmt.Sprintf("%s/local/%d", server.URL, revision.Add(1))
		if err := s.settings.save(st); err != nil {
			b.Fatal(err)
		}
	}
	call := func(ctx context.Context, name string) {
		if _, err := s.Dispatch(ctx, name, []byte("[]")); err != nil {
			b.Fatal(name, err)
		}
	}
	save()
	for _, name := range []string{"NewSource", "Reconnect", "Changed", "StoppedUnchanged"} {
		b.Run(name, func(b *testing.B) {
			if name == "StoppedUnchanged" {
				call(b.Context(), "stop")
				call(b.Context(), "updateSubscription")
			} else if name != "NewSource" {
				call(b.Context(), "start")
				if name == "Reconnect" {
					call(b.Context(), "stop")
				}
			}
			downloads.Store(0)
			counter.launches.Store(0)
			b.ReportAllocs()
			for b.Loop() {
				if name == "StoppedUnchanged" {
					call(b.Context(), "updateSubscription")
				} else if name == "Changed" {
					revision.Add(1)
					call(b.Context(), "updateSubscription")
				} else {
					b.StopTimer()
					if name == "NewSource" {
						save()
					}
					b.StartTimer()
					call(b.Context(), "start")
					b.StopTimer()
					call(b.Context(), "stop")
					b.StartTimer()
				}
			}
			b.ReportMetric(float64(downloads.Load())/float64(b.N), "fetch/op")
			b.ReportMetric(float64(counter.launches.Load())/float64(b.N), "exe/op")
		})
	}
}

func localSubscription(size int) ([]byte, []string) {
	var data strings.Builder
	data.WriteString("proxies:\n")
	names := make([]string, size)
	for i := range names {
		names[i] = fmt.Sprintf("local-%03d", i)
		fmt.Fprintf(&data, "  - {name: %s, type: direct}\n", names[i])
	}
	fmt.Fprintf(&data, "proxy-groups:\n  - {name: 节点选择, type: select, proxies: [%s]}\nrules: [\"MATCH,节点选择\"]\n", strings.Join(names, ","))
	return []byte(data.String()), names
}

func BenchmarkLiveReconnectList(b *testing.B) {
	body, names := localSubscription(4096)
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		_, _ = w.Write(body)
	}))
	b.Cleanup(server.Close)
	s, _ := realCore(b, server.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Strategy, st.SelectedNode = server.URL, "subscription", "manual", names[2521]
	if err := s.settings.save(st); err != nil {
		b.Fatal(err)
	}
	start := func() {
		result, err := s.Execute(b.Context(), "start", nil)
		if err != nil {
			b.Fatal(err)
		}
		snap := result.(AppSnapshot)
		if len(snap.Nodes) != len(names) || snap.CurrentNode != st.SelectedNode || snap.Mode != st.Mode {
			b.Fatal("incorrect state on reconnect")
		}
	}
	stop := func() {
		if _, err := s.Execute(b.Context(), "stop", nil); err != nil {
			b.Fatal(err)
		}
	}
	start()
	stop()
	b.ReportAllocs()
	for b.Loop() {
		start()
		b.StopTimer()
		stop()
		b.StartTimer()
	}
	if downloads.Load() != 1 {
		b.Fatal("unexpected download")
	}
}

func BenchmarkLiveUnchangedList(b *testing.B) {
	body, names := localSubscription(256)
	var conditional atomic.Bool
	var transferred atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("ETag", `"one"`)
		if conditional.Load() && req.Header.Get("If-None-Match") == `"one"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		transferred.Add(int64(len(body)))
		_, _ = w.Write(body)
	}))
	b.Cleanup(server.Close)
	s, _ := realCore(b, server.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Strategy, st.SelectedNode = server.URL, "subscription", "manual", names[42]
	if err := s.settings.save(st); err != nil {
		b.Fatal(err)
	}
	if _, err := s.Dispatch(b.Context(), "start", []byte("[]")); err != nil {
		b.Fatal(err)
	}
	for _, name := range []string{"Body", "NotModified"} {
		b.Run(name, func(b *testing.B) {
			conditional.Store(name == "NotModified")
			transferred.Store(0)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := s.Dispatch(b.Context(), "updateSubscription", []byte("[]")); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(transferred.Load())/float64(b.N), "body-B/op")
		})
	}
}

func TestLiveCanceledSettingsBeforeCommit(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"proxy", "reload"} {
		t.Run(name, func(t *testing.T) {
			s, f := localDelivery(t)
			callSnapshot(t, s, "saveSettings", `[{"systemProxyEnabled":false},"advanced-save"]`)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			p := &canceledClaim{PlatformAdapter: s.platform, cancel: cancel}
			s.platform = p
			callSnapshot(t, s, "start", "[]")
			extra := ""
			if name == "reload" {
				extra = `,"subscriptionUrl":"` + f.server.URL + `/same"`
			}
			args := `[{"systemProxyEnabled":true` + extra + `},"advanced-save"]`
			_, err := s.Dispatch(ctx, "saveSettings", []byte(args))
			st, readErr := NewSettingsStore(s.opts.DataDir).Read()
			if !errors.Is(err, context.Canceled) || readErr != nil || st.SystemProxyEnabled || st.LocalSubscriptionURL != f.server.URL+"/good" || !p.restored || s.systemProxyActive {
				t.Errorf("canceled save: err=%v read=%v proxy=%t wrongSource=%t restored=%t active=%t", err, readErr, st.SystemProxyEnabled, st.LocalSubscriptionURL != f.server.URL+"/good", p.restored, s.systemProxyActive)
			}
			f.checkLocal(t, s)
		})
	}
}
