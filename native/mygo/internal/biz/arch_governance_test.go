package biz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPureLocalPreferencesDoNotBlockOnLifecycleLock(t *testing.T) {
	var loginEnabled atomic.Bool
	svc, err := NewService(Options{
		Platform:     testPlatform(),
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.3.11",
		GetOpenAtLogin: func() bool {
			return loginEnabled.Load()
		},
		SetOpenAtLogin: func(v bool) error {
			loginEnabled.Store(v)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	// Simulate a slow lifecycle operation holding lifecycleMu.
	svc.lifecycleMu.Lock()
	locked := true
	defer func() {
		if locked {
			svc.lifecycleMu.Unlock()
		}
	}()

	runFast := func(name string, fn func() error) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- fn() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%s failed while lifecycleMu held: %v", name, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s blocked on lifecycleMu", name)
		}
	}

	runFast("toggleFavoriteNode", func() error {
		_, err := svc.Dispatch(context.Background(), "toggleFavoriteNode", []byte(`["香港 01"]`))
		return err
	})
	runFast("setOpenAtLogin", func() error {
		_, err := svc.Dispatch(context.Background(), "setOpenAtLogin", []byte(`[true]`))
		return err
	})
	runFast("saveSettings(pure-local)", func() error {
		_, err := svc.Dispatch(context.Background(), "saveSettings", []byte(`[{
			"themePreference":"dark",
			"desktopPetEnabled":false,
			"closeBehavior":"quit",
			"menuBarDisplay":"speed",
			"autoConnectOnLaunch":true,
			"closeConnectionsOnNodeSwitch":false,
			"subscriptionRefreshIntervalHours":6,
			"delayTestTarget":"cloudflare",
			"delayTestTimeoutMs":3000
		}]`))
		return err
	})

	svc.lifecycleMu.Unlock()
	locked = false

	st, err := svc.CurrentSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.FavoriteNodes, []string{"香港 01"}) || !loginEnabled.Load() {
		t.Fatalf("favorite/login not persisted: fav=%v login=%v", st.FavoriteNodes, loginEnabled.Load())
	}
	if st.ThemePreference != "dark" || st.DesktopPetEnabled || st.CloseBehavior != "quit" ||
		st.MenuBarDisplay != "speed" || !st.AutoConnectOnLaunch || st.CloseConnectionsOnNodeSwitch ||
		st.SubscriptionRefreshIntervalHours != 6 || st.DelayTestTarget != "cloudflare" || st.DelayTestTimeoutMs != 3000 {
		t.Fatalf("pure local preferences mismatch: %+v", st.FeatureSettings)
	}
	targets, timeoutMs := svc.mihomo.delayTestConfig()
	if len(targets) != 1 || targets[0] != secureCloudflareHealthCheckURL || timeoutMs != 3000 {
		t.Fatalf("delay test config not updated: targets=%v timeout=%d", targets, timeoutMs)
	}
}

func TestConcurrentPrefsAndLifecycleMutationsRaceAndPreserveUpdates(t *testing.T) {
	var login atomic.Bool
	svc, err := NewService(Options{
		Platform:       testPlatform(),
		ResourcesDir:   t.TempDir(),
		DataDir:        t.TempDir(),
		AppVersion:     "2.3.11",
		GetOpenAtLogin: func() bool { return login.Load() },
		SetOpenAtLogin: func(v bool) error { login.Store(v); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	// Verify a favorite added while a lifecycle reload is mid-flight is not overwritten on commit.
	reloadEntered := make(chan struct{}, 1)
	releaseReload := make(chan struct{})
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut && r.URL.Path == "/configs" {
			select {
			case reloadEntered <- struct{}{}:
			default:
			}
			<-releaseReload
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	})
	callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"手工","kind":"manual","nodeLinks":"socks5://127.0.0.1:1#HK-01","activate":true}]`)
	st, err := svc.CurrentSettings()
	if err != nil {
		t.Fatal(err)
	}
	attachMockRunningCore(t, svc, ctrl, st.EffectiveSourceKey())

	ruleDone := make(chan error, 1)
	go func() {
		_, err := svc.Dispatch(context.Background(), "addUserRule", []byte(`[{"type":"DOMAIN","value":"example.com","action":"DIRECT"}]`))
		ruleDone <- err
	}()
	select {
	case <-reloadEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("addUserRule did not enter reload")
	}

	// While addUserRule holds lifecycleMu across controller reload, mutate favorites and theme.
	// Dispatch returns after ReadSnapshot (which waits for catalog replacement), while the
	// settings.json write itself must complete immediately under prefsMu without waiting.
	var prefWg sync.WaitGroup
	var favErr, themeErr error
	prefWg.Go(func() {
		_, favErr = svc.Dispatch(context.Background(), "toggleFavoriteNode", []byte(`["HK-01"]`))
	})
	prefWg.Go(func() {
		_, themeErr = svc.Dispatch(context.Background(), "saveSettings", []byte(`[{"themePreference":"dark"}]`))
	})
	deadline := time.Now().Add(time.Second)
	for {
		cur, err := svc.CurrentSettings()
		if err == nil && slices.Equal(cur.FavoriteNodes, []string{"HK-01"}) && cur.ThemePreference == "dark" {
			break
		}
		if time.Now().After(deadline) {
			close(releaseReload)
			t.Fatalf("pure-local preferences did not persist while lifecycleMu was held: fav=%v theme=%q err=%v", cur.FavoriteNodes, cur.ThemePreference, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(releaseReload)

	if err := <-ruleDone; err != nil {
		t.Fatalf("addUserRule failed: %v", err)
	}
	prefWg.Wait()
	if favErr != nil || themeErr != nil {
		t.Fatalf("concurrent pure-local pref dispatch failed: fav=%v theme=%v", favErr, themeErr)
	}
	after, err := svc.CurrentSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(after.FavoriteNodes, []string{"HK-01"}) || after.ThemePreference != "dark" || len(after.UserRules) != 1 {
		t.Fatalf("lost concurrent local preference during lifecycle commit: fav=%v theme=%q rules=%+v",
			after.FavoriteNodes, after.ThemePreference, after.UserRules)
	}

	// Detach mock core and hammer concurrent prefs + lifecycle mutations under -race.
	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = nil
	svc.mihomo.ports = RuntimePorts{}
	svc.mihomo.mu.Unlock()
	svc.stateMu.Lock()
	svc.status = "stopped"
	svc.stateMu.Unlock()

	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 12 {
			theme := "light"
			if i%2 == 0 {
				theme = "dark"
			}
			_, _ = svc.Dispatch(context.Background(), "saveSettings", []byte(`[{"themePreference":"`+theme+`","delayTestTimeoutMs":2000}]`))
		}
	})
	wg.Go(func() {
		for range 12 {
			_, _ = svc.Dispatch(context.Background(), "toggleFavoriteNode", []byte(`["HK-01"]`))
			_, _ = svc.Dispatch(context.Background(), "setOpenAtLogin", []byte(`[true]`))
		}
	})
	wg.Go(func() {
		for i := range 8 {
			mode := "rule"
			if i%2 == 0 {
				mode = "global"
			}
			_, _ = svc.Dispatch(context.Background(), "saveSettings", []byte(`[{"mode":"`+mode+`","closeBehavior":"tray"}]`))
			if i%4 == 0 {
				_, _ = svc.Dispatch(context.Background(), "resetSettings", []byte(`[]`))
			}
		}
	})
	wg.Wait()
}

func TestSettingsHotUpdateLIFORollbackOrder(t *testing.T) {
	var mu sync.Mutex
	var events []string
	currentSel := "自动节点"

	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/configs":
			var body struct {
				Mode string `json:"mode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			events = append(events, "mode:"+body.Mode)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return true
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			var body struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			currentSel = body.Name
			events = append(events, "select:"+body.Name)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return true
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			mu.Lock()
			selNow := currentSel
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					SelectorName: map[string]any{"type": "Selector", "now": selNow, "all": []string{"自动节点", "JP-01", "DIRECT"}},
					"自动节点":       map[string]any{"type": "URLTest", "now": "JP-01", "all": []string{"JP-01"}},
				},
				"Delays": map[string]int{"JP-01": 30},
			})
			return true
		case r.Method == http.MethodGet && r.URL.Path == "/group":
			mu.Lock()
			selNow := currentSel
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": []map[string]any{
					{"name": SelectorName, "type": "Selector", "now": selNow, "all": []string{"自动节点", "JP-01", "DIRECT"}},
					{"name": "自动节点", "type": "URLTest", "now": "JP-01", "all": []string{"JP-01"}},
				},
			})
			return true
		}
		return false
	})

	plat := &recordingProxyPlatform{
		PlatformAdapter: testPlatform(),
		onEvent: func(ev string) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	}
	dir := t.TempDir()
	svc, err := NewService(Options{
		Platform:     plat,
		ResourcesDir: t.TempDir(),
		DataDir:      dir,
		AppVersion:   "2.3.11",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"手工","kind":"manual","nodeLinks":"socks5://127.0.0.1:1#JP-01","activate":true}]`)
	st, err := svc.CurrentSettings()
	if err != nil {
		t.Fatal(err)
	}
	attachMockRunningCore(t, svc, ctrl, st.EffectiveSourceKey())

	// Make settings.json commit fail after mode + selection + proxy disable all succeed.
	blocker := filepath.Join(dir, "blocked-dir")
	if err := os.WriteFile(blocker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	origPath := svc.settings.filePath
	svc.settings.filePath = filepath.Join(blocker, "settings.json")
	t.Cleanup(func() { svc.settings.filePath = origPath })

	mu.Lock()
	events = nil
	mu.Unlock()

	_, err = svc.Dispatch(context.Background(), "saveSettings", []byte(`[{"mode":"global","strategy":"direct","systemProxyEnabled":false}]`))
	if err == nil {
		t.Fatal("expected settings commit failure to trigger rollback")
	}

	mu.Lock()
	gotEvents := slices.Clone(events)
	mu.Unlock()
	// Forward: mode:global -> select:DIRECT -> proxy:restore
	// LIFO Rollback: proxy:enable -> select:自动节点 -> mode:rule
	wantOrder := []string{
		"mode:global",
		"select:DIRECT",
		"proxy:restore",
		"proxy:enable",
		"select:自动节点",
		"mode:rule",
	}
	if !slices.Equal(gotEvents, wantOrder) {
		t.Fatalf("hot-update LIFO rollback events = %v, want %v", gotEvents, wantOrder)
	}
}

type recordingProxyPlatform struct {
	PlatformAdapter
	onEvent func(string)
}

func (p *recordingProxyPlatform) EnableSystemProxy(context.Context, string, int) error {
	p.onEvent("proxy:enable")
	return nil
}

func (p *recordingProxyPlatform) RestoreSystemProxy(context.Context, string) error {
	p.onEvent("proxy:restore")
	return nil
}

func TestCloseGroupConnectionsPrefersSingleDeleteEndpointAndFallbacks(t *testing.T) {
	t.Run("default single DELETE /connections/group", func(t *testing.T) {
		var mu sync.Mutex
		var groupReqs [][]string
		var legacyDesktopReads, legacyDeleteByID int

		ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
			switch {
			case r.Method == http.MethodDelete && r.URL.Path == "/connections/group":
				mu.Lock()
				groupReqs = append(groupReqs, slices.Clone(r.URL.Query()["group"]))
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"closed":2}`))
				return true
			case r.Method == http.MethodGet && r.URL.Path == "/connections/desktop":
				mu.Lock()
				legacyDesktopReads++
				mu.Unlock()
				return false
			case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/connections/"):
				mu.Lock()
				legacyDeleteByID++
				mu.Unlock()
				return false
			}
			return false
		})
		svc := cloudTestService(t, t.TempDir(), "")
		attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")

		if err := svc.mihomo.CloseGroupConnections(context.Background(), SelectorName, "JP 01", "DIRECT", "JP 01"); err != nil {
			t.Fatalf("CloseGroupConnections: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(groupReqs) != 1 || !slices.Equal(groupReqs[0], []string{SelectorName, "JP 01"}) {
			t.Fatalf("groupReqs = %v, want single request with [%q, \"JP 01\"]", groupReqs, SelectorName)
		}
		if legacyDesktopReads != 0 || legacyDeleteByID != 0 {
			t.Fatalf("unexpected legacy fallback calls: desktop=%d deleteByID=%d", legacyDesktopReads, legacyDeleteByID)
		}
	})

	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNoContent} {
		t.Run("fallback on status "+http.StatusText(status), func(t *testing.T) {
			var mu sync.Mutex
			var closedIDs []string
			ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
				switch {
				case r.Method == http.MethodDelete && r.URL.Path == "/connections/group":
					w.WriteHeader(status)
					return true
				case r.Method == http.MethodGet && r.URL.Path == "/connections/desktop":
					_ = json.NewEncoder(w).Encode(ConnectionsSnapshot{
						TotalCount: 2,
						Connections: []ActiveConnection{
							{ID: "c-proxy", Chains: []string{"JP 01", SelectorName}},
							{ID: "c-direct", Chains: []string{"DIRECT", SelectorName}},
						},
					})
					return true
				case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/connections/"):
					id, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/connections/"))
					mu.Lock()
					closedIDs = append(closedIDs, id)
					mu.Unlock()
					w.WriteHeader(http.StatusNoContent)
					return true
				}
				return false
			})
			svc := cloudTestService(t, t.TempDir(), "")
			attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")

			if err := svc.mihomo.CloseGroupConnections(context.Background(), SelectorName); err != nil {
				t.Fatalf("fallback CloseGroupConnections failed: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(closedIDs, []string{"c-proxy"}) {
				t.Fatalf("fallback closed %v, want [c-proxy]", closedIDs)
			}
		})
	}

	t.Run("propagates 500 without fallback", func(t *testing.T) {
		var legacyCalls atomic.Int32
		ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method == http.MethodDelete && r.URL.Path == "/connections/group" {
				w.WriteHeader(http.StatusInternalServerError)
				return true
			}
			if r.URL.Path == "/connections/desktop" {
				legacyCalls.Add(1)
			}
			return false
		})
		svc := cloudTestService(t, t.TempDir(), "")
		attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")

		err := svc.mihomo.CloseGroupConnections(context.Background(), SelectorName)
		if !errors.Is(err, controllerStatus(http.StatusInternalServerError)) || legacyCalls.Load() != 0 {
			t.Fatalf("expected 500 error without fallback: err=%v legacy=%d", err, legacyCalls.Load())
		}
	})
}

func TestAllocateRuntimePortsCustomMixedDistinct(t *testing.T) {
	custom := randomPreferredPort(nil)
	ports, err := AllocateRuntimePorts(custom, false)
	if err != nil {
		t.Fatalf("AllocateRuntimePorts(%d): %v", custom, err)
	}
	if ports.MixedPort != custom || ports.ControllerPort == custom || ports.DNSPort == custom || ports.ControllerPort == ports.DNSPort {
		t.Fatalf("invalid custom runtime ports: %+v", ports)
	}
	if !isPreferredAutoPort(ports.ControllerPort) || !isPreferredAutoPort(ports.DNSPort) {
		t.Fatalf("controller/DNS ports outside preferred range: %+v", ports)
	}
}

func TestNoticeFilterNarrowedEnglishPatterns(t *testing.T) {
	excludeRe := regexp.MustCompile(noticeExcludeFilter)

	allowed := []string{
		"Singapore Official IPLC",
		"HK Official 01",
		"JP Official BGP",
		"JP Reset-Free",
		"US Reset 01",
		"HK IP Address 01",
		"US Address 02",
		"中国联通 Official 01",
		"Unicom Reset-Free 01",
		"JP Unofficial 02",
	}
	for _, name := range allowed {
		if IsBlockedSelectableNodeName(name) {
			t.Errorf("IsBlockedSelectableNodeName falsely blocked legitimate node %q", name)
		}
		if excludeRe.MatchString(name) {
			t.Errorf("noticeExcludeFilter falsely matched legitimate node %q", name)
		}
	}

	blocked := []string{
		"Official Website: example.com",
		"Official Site - demo.org",
		"Official URL: https://demo.org",
		"Official Domain",
		"Official Group @demo",
		"Official Channel @demo",
		"Official Notice",
		"Official-Website",
		"Website Address: demo.com",
		"Latest Address: demo.com",
		"Permanent Address: demo.com",
		"Reset Remaining: 10 days",
		"Reset Date: 2026-12-31",
		"Reset Day: 15",
		"Reset Days: 12",
		"Reset Traffic",
		"Next Reset: 5 days",
		"Next-Reset 2026-12-31",
		"Traffic: 120 GB",
		"Remaining: 80 GB",
		"Subscription Active",
		"Subscribe Now",
		"Expire: 2027-01-01",
		"Unicom Official Website",
		"Telecom Next Reset: 5d",
	}
	for _, name := range blocked {
		if !IsBlockedSelectableNodeName(name) {
			t.Errorf("IsBlockedSelectableNodeName failed to block notice %q", name)
		}
		if !excludeRe.MatchString(name) {
			t.Errorf("noticeExcludeFilter failed to match notice %q", name)
		}
	}
}
