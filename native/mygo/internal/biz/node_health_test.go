package biz

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestHealthScopeAndRollback(t *testing.T) {
	const url = "https://example.invalid/sub?a=1&b=2"
	const node = "日本 01"
	const windowsKey = "6bd054dc9195dd230df7467028c6345d4f7b79e47303718506d29175a2ba350c"
	if availabilityKey(url, node) != windowsKey {
		t.Fatal("incompatible with original Windows key")
	}
	for _, key := range []string{node, windowsKey} {
		base := t.TempDir()
		saveFixture(t, base, "settings.json", map[string]any{"settingsVersion": 6, "subscriptionUrl": url})
		health := nodeHealthFile{Version: 2, AvailabilityByNode: map[string]StoredNodeAvailability{
			key: {NodeName: node, Date: time.Now().Format("2006-01-02"), TotalCount: 15, AvailableCount: 14, Percent: 93, Tone: "success"},
		}}
		saveFixture(t, base, "node-health.json", health)
		original := readFixture(t, base, "node-health.json")
		profile, err := PrepareProfile(t.Context(), base)
		if err != nil {
			t.Fatal(err)
		}
		s := NewNodeHealthStore(profile)
		delay := 42
		result := s.Snapshot(url, node, true, []ProxyNode{{Active: true, Name: node, Delay: delay}})
		if result.DelayStatus != "measured" || result.Delay != 42 || result.Availability.Status != "measured" || *result.Availability.Percent != 93 {
			t.Fatal(result)
		}
		if other := s.Snapshot(url+"/new", node, true, nil); other.Availability.Status != "untested" || other.Delay != 0 {
			t.Fatal(other)
		}
		path := s.filePath
		s.filePath = profile // force a replace failure
		if err := s.SaveAvailability(url, node, []ConnectivityResult{{Status: "failed"}}); err == nil {
			t.Fatal("failed write treated as success")
		}
		if got := s.Snapshot(url, node, true, nil); got.Availability.Tone != "success" {
			t.Fatal("cache changed after rejected write", got)
		}
		s.filePath = path
		if err := s.SaveAvailability(url, node, []ConnectivityResult{{Status: "failed"}}); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(original, readFixture(t, base, "node-health.json")) || bytes.Contains(readFixture(t, profile, "node-health.json"), []byte("example.invalid")) {
			t.Fatal("touched original or saved subscription in health file")
		}
		if got := NewNodeHealthStore(profile).Snapshot(url, node, true, nil); got.Availability.Tone != "danger" {
			t.Fatal(got)
		}
	}
}

// Aborting the one IPC request must leave the rest of the queue untouched.
// All URLs point to a loopback handler even if cancellation regresses.
func TestLiveConnectivityCancel(t *testing.T) {
	var requests atomic.Int32
	first, closed := make(chan string, 1), make(chan struct{}, 1)
	handler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub" {
			fmt.Fprint(w, "proxies: [{name: local, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [local]}]\nrules: [\"MATCH,节点选择\"]\n")
			return
		}
		if requests.Add(1) == 1 {
			first <- r.URL.Path
			<-r.Context().Done()
			closed <- struct{}{}
		}
	}))
	t.Cleanup(handler.Close)
	old := connectivityServices
	connectivityServices = append([]connectivityServiceDef(nil), old...)
	for i := range connectivityServices {
		connectivityServices[i].ProbeURL = handler.URL + "/" + connectivityServices[i].Key
	}
	t.Cleanup(func() { connectivityServices = old })
	s, _ := realCore(t, handler.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = handler.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	done := make(chan error, 1)
	go func() {
		_, err := s.Dispatch(t.Context(), "testAllConnectivity", []byte(`[{"requestId":"op-connectivity"}]`))
		done <- err
	}()
	select {
	case path := <-first:
		if path != "/steam" {
			t.Fatal(path)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first request never reached loopback")
	}
	if !s.CancelOperation("op-connectivity") {
		t.Fatal("no active operation")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("batch stuck")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("target still held open")
	}
	if _, err := os.Stat(filepath.Join(s.opts.DataDir, "node-health.json")); !errors.Is(err, os.ErrNotExist) || requests.Load() != 1 {
		t.Fatal("incomplete batch committed or issued more than one request", err, requests.Load())
	}
}

func TestConnectivityOriginAndFinalCancellation(t *testing.T) {
	const scope = "https://example.invalid/sub"
	for _, batch := range []bool{false, true} {
		for _, scenario := range []string{"stable", "failed-first-read", "switch", "replace", "cancel"} {
			t.Run(fmt.Sprintf("batch=%v/%s", batch, scenario), func(t *testing.T) {
				s := cloudTestService(t, t.TempDir(), "")
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var reads atomic.Int32
				ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
					switch r.URL.Path {
					case "/group":
						n := reads.Add(1)
						if n == 1 && scenario == "failed-first-read" {
							w.WriteHeader(http.StatusServiceUnavailable)
							return true
						}
						if n == 2 && scenario == "switch" {
							fmt.Fprintf(w, `{"proxies":[{"name":%q,"type":"Selector","now":"HK-01","all":["JP-01","HK-01"]}]}`, SelectorName)
							return true
						}
						if n == 2 && scenario == "cancel" {
							cancel()
						}
					case "/connections/route":
						fmt.Fprint(w, `{"chains":["JP-01"]}`)
						return true
					case "/trace":
						if scenario == "replace" {
							s.mihomo.mu.Lock()
							s.mihomo.loadedSubURL = scope + "/other"
							s.mihomo.mu.Unlock()
						}
						fmt.Fprint(w, "ip=203.0.113.1\nloc=JP\ncolo=NRT\n")
						return true
					}
					return false
				})
				attachMockRunningCore(t, s, ctrl, scope)
				s.mihomo.mu.Lock()
				s.mihomo.ports.MixedPort = ctrl.Listener.Addr().(*net.TCPAddr).Port
				s.mihomo.mu.Unlock()
				old := connectivityServices
				connectivityServices = []connectivityServiceDef{{Key: "cloudflare", ProbeURL: ctrl.URL + "/trace", Kind: "trace"}}
				t.Cleanup(func() { connectivityServices = old })

				var results []ConnectivityResult
				var err error
				if batch {
					results, err = s.connectivityBatch(ctx, nil)
				} else {
					var r ConnectivityResult
					r, err = s.testConnectivity(ctx, "cloudflare")
					results = []ConnectivityResult{r}
				}
				if scenario == "cancel" {
					if !errors.Is(err, context.Canceled) {
						t.Fatal("final cancellation swallowed", err)
					}
				} else if err != nil || len(results) != 1 || results[0].IP != "203.0.113.1" {
					t.Fatal(results, err)
				}
				s.stateMu.Lock()
				ip := s.lastNetwork.PublicIP
				s.stateMu.Unlock()
				if (ip != "") != (scenario == "stable") {
					t.Fatal("wrong exit saved", ip)
				}
				health := s.health.Snapshot(scope, "JP-01", true, nil)
				if (health.Availability.Status == "measured") != (batch && scenario == "stable") {
					t.Fatal("wrong availability saved", health.Availability)
				}
			})
		}
	}
}

func TestCancelBeforeRegistration(t *testing.T) {
	s := &Service{activeOps: make(map[string]*context.CancelFunc)}
	for i := range 80 {
		s.CancelOperation(fmt.Sprintf("test-%d", i))
	}
	if len(s.earlyCancels) > 64 {
		t.Fatal("unbounded pending cancellations")
	}
	req := &OperationRequest{RequestID: "test-79"}
	ctx, done := s.withOperation(t.Context(), req)
	doneEarly := ctx.Err()
	done()
	if !errors.Is(doneEarly, context.Canceled) || len(s.activeOps) != 0 {
		t.Fatalf("early cancel lost: %v", doneEarly)
	}
	s.CancelOperation("expired")
	s.earlyCancels["expired"] = time.Now().Add(-time.Second)
	for _, id := range []string{req.RequestID, "expired", "other"} {
		ctx, done := s.withOperation(t.Context(), &OperationRequest{RequestID: id})
		if ctx.Err() != nil || !s.CancelOperation(id) || ctx.Err() != context.Canceled {
			t.Fatalf("stale or unrelated cancellation for %s", id)
		}
		done()
	}
}

func TestExitObservationIsSingleAndScoped(t *testing.T) {
	s := cloudTestService(t, t.TempDir(), "")
	s.opts.ProbeExit = true
	var calls atomic.Int32
	first := make(chan struct{})
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/connections/route":
			fmt.Fprint(w, `{"chains":["JP-01","节点选择"]}`)
		case "/exit":
			if calls.Add(1) == 1 {
				close(first)
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
				}
				fmt.Fprint(w, "ip=203.0.113.1\nloc=DE\n")
				return true
			}
			fmt.Fprint(w, "ip=2001:db8::42\nloc=JP\ncolo=NRT\n")
		default:
			return false
		}
		return true
	})
	attachMockRunningCore(t, s, ctrl, "https://example.invalid/sub")
	s.mihomo.mu.Lock()
	s.mihomo.ports.MixedPort = ctrl.Listener.Addr().(*net.TCPAddr).Port
	s.mihomo.mu.Unlock()
	old := connectivityServices
	connectivityServices = []connectivityServiceDef{{Key: "cloudflare", ProbeURL: ctrl.URL + "/exit", Kind: "trace"}}
	t.Cleanup(func() { s.clearNetworkOverview(); connectivityServices = old })
	observe := func(name string) { s.stateMu.Lock(); defer s.stateMu.Unlock(); s.observeExitLocked(name) }
	observe("JP-01")
	select {
	case <-first:
	case <-time.After(3 * time.Second):
		t.Fatal("missing first trace")
	}
	observe("HK-01")
	observe("JP-01")
	for range 10 {
		observe("JP-01")
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		s.stateMu.Lock()
		done, overview := s.exitCancel == nil, s.lastNetwork
		s.stateMu.Unlock()
		if done {
			if calls.Load() != 2 || overview.PublicIP != "2001:db8::42" || overview.Region != "日本" {
				t.Fatal(calls.Load(), overview)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("exit observation did not complete")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, key := range []string{"chatgpt", "gemini"} {
		if s.rememberConnectivity(ConnectivityResult{Key: key, Status: "available", IP: "198.51.100.42", Chains: []string{"HK-01"}}) {
			t.Fatal("service-specific route replaced exit")
		}
	}
}

func TestLiveRoutedAvailability(t *testing.T) {
	backend := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub" {
			fmt.Fprint(w, "proxies: [{name: Local, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [Local]}]\nrules: [\"MATCH,节点选择\"]\n")
			return
		}
		fmt.Fprint(w, "ip=203.0.113.2\nloc=JP\n")
	}))
	t.Cleanup(backend.Close)
	ca := filepath.Join(t.TempDir(), "loopback.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: backend.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	old := connectivityServices
	connectivityServices = []connectivityServiceDef{{Key: "cloudflare", ProbeURL: backend.URL + "/trace", Kind: "trace"}}
	t.Cleanup(func() { connectivityServices = old })
	s, _ := realCore(t, backend.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Strategy, st.SelectedNode = backend.URL+"/sub", "subscription", "manual", "Local"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	for _, name := range []string{"DIRECT", "Local"} {
		if name != "DIRECT" {
			callSnapshot(t, s, "addUserRule", `[{"type":"IP-CIDR","value":"127.0.0.1/32","action":"PROXY"}]`)
		}
		rows, err := s.connectivityBatch(t.Context(), nil)
		if err != nil || len(rows) != 1 || len(rows[0].Chains) == 0 || rows[0].Chains[0] != name {
			t.Fatal(name, rows, err)
		}
		snap := callSnapshot(t, s, "getSnapshot", "[]")
		if (snap.Network.PublicIP != "") != (name == "Local") || (snap.NodeHealth.Availability.Status == "measured") != (name == "Local") {
			t.Fatalf("wrong network and node scores for %s: %+v %+v", name, snap.Network, snap.NodeHealth)
		}
	}
}

func TestSplitSiteResultsByObservedExit(t *testing.T) {
	results := []ConnectivityResult{
		{Key: "steam", Chains: []string{"SG", "节点选择"}, Status: "available"},
		{Key: "chatgpt", Chains: []string{"JP", "AI"}, Status: "blocked"},
		{Key: "github", Chains: []string{"DIRECT"}, Status: "available"},
		{Key: "flow", Status: "timeout"},
	}
	byNode := routedConnectivity(results)
	if len(byNode) != 2 || len(byNode["SG"]) != 1 || len(byNode["JP"]) != 1 {
		t.Fatal(byNode)
	}
	health := NewNodeHealthStore(t.TempDir())
	if err := health.saveByNode(healthScope("url", "a"), byNode); err != nil {
		t.Fatal(err)
	}
	for node, pct := range map[string]int{"SG": 100, "JP": 0} {
		result := health.Snapshot(healthScope("url", "a"), node, true, nil)
		if result.Availability.Percent == nil || *result.Availability.Percent != pct || result.Availability.TotalCount != 1 {
			t.Fatal(result)
		}
		if health.Snapshot(healthScope("url", "b"), node, true, nil).Availability.Status != "untested" {
			t.Fatal("cross-subscription leakage")
		}
	}
}
