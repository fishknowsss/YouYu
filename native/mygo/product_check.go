//go:build youyucheck

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func fixtureNodeCount() int {
	if liveNetworkCheck {
		return 1
	}
	if os.Getenv("YOUYU_VERIFY_LARGE_NODES") == "1" {
		return 4096
	}
	return 256
}

// The native acceptance window uses real stores and renderer actions in an
// ephemeral account. Its TLS endpoints and diagnostics are loopback-only.
func configureWindowFixture() (string, func(), error) {
	if verifyDelivery() {
		// Business.start creates a fresh, isolated profile before calling us.
		// Missing or truncated, the main file must recover before the first view.
		for suffix, data := range map[string]string{
			"":       "{damaged",
			".bak":   `{"version":4,"totalUpload":30,"totalDownload":38,"sampleId":"91e45e80-8fe8-43a0-94c0-632031f0dfea"}`,
			".delta": `{"id":"91e45e80-8fe8-43a0-94c0-632031f0dfea","upload":7,"download":11,"recordedAt":"2026-12-10T00:00:00Z"}`,
		} {
			if suffix == "" && os.Getenv("YOUYU_VERIFY_DELIVERY") == "missing" {
				continue
			}
			if err := os.WriteFile(filepath.Join(dataDir, "local-usage.json"+suffix), []byte(data), 0600); err != nil {
				return "", nil, err
			}
		}
	}
	var server *httptest.Server
	var fixtureMu sync.Mutex
	gate := make(chan struct{})
	releaseProbe = sync.OnceFunc(func() { close(gate) })
	probeRequests.Store(0)
	cfg := map[string]any{"version": 1, "enabled": true, "canEditManagedConfig": true, "directRules": []string{}, "proxyRules": []string{}}
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/probe/") {
			probeRequests.Add(1)
			switch r.URL.Path {
			case "/probe/steamNetwork":
				select {
				case <-gate:
				case <-r.Context().Done():
					return
				}
			case "/probe/flow":
				w.WriteHeader(451)
				return
			}
			fmt.Fprint(w, "loc=JP\n")
			return
		}
		switch r.URL.Path {
		case "/api/activate":
			fmt.Fprintf(w, `{"name":"本机验收","userId":"window-user","deviceId":"window-device","traffic":{"totalUpload":0,"totalDownload":0,"todayUpload":0,"todayDownload":0,"date":"%s"}}`, time.Now().Format("2006-01-02"))
		case "/missing":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/bad":
			fmt.Fprint(w, "proxies: [{name: bad, type: invalid-transport}]\n")
		case "/sub", "/same":
			if r.URL.Path == "/same" {
				sameRequests.Add(1)
			}
			if pauseSubscription.Load() {
				pendingSubscription.Add(1)
				defer pendingSubscription.Add(-1)
				<-r.Context().Done()
				return
			}
			w.Header().Set("Content-Type", "text/yaml")
			count := fixtureNodeCount()
			names := []string{"Live Direct"}
			// Leave Japan absent to exercise automatic regional fallback.
			regions := []string{"香港", "台湾", "新加坡", "美国", "英国", "韩国"}
			fmt.Fprintln(w, "proxies:\n  - {name: Live Direct, type: direct}")
			for i := 1; i < count; i++ {
				name, kind := fmt.Sprintf("Local %03d", i), "direct"
				if i == count-1 {
					kind = "reject"
				} else if i > 3 {
					name += " " + regions[i%len(regions)]
				}
				names = append(names, name)
				fmt.Fprintf(w, "  - {name: %s, type: %s}\n", name, kind)
			}
			fmt.Fprintf(w, "proxy-groups:\n  - {name: 节点选择, type: select, proxies: [%s]}\nrules:\n  - MATCH,节点选择\n", strings.Join(names, ", "))
			return
		case "/api/config":
			if policyUnavailable.Load() {
				failedPolicies.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if liveNetworkCheck {
				fmt.Fprintf(w, `{"config":{"version":1,"enabled":true,"ruleProfile":"subscription","subscriptionUrl":"%s/sub","directRules":[],"proxyRules":[]}}`, server.URL)
				return
			}
			if r.Method == http.MethodGet && pauseSync.Load() {
				pendingSync.Add(1)
				defer pendingSync.Add(-1)
				<-r.Context().Done()
				return
			}
			fixtureMu.Lock()
			defer fixtureMu.Unlock()
			if r.Method == http.MethodPost {
				var body struct {
					SubscriptionURL string
					RuleProfile     string
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					http.Error(w, "bad request", 400)
					return
				}
				if body.SubscriptionURL != "" {
					cfg["subscriptionUrl"] = body.SubscriptionURL
				}
				if body.RuleProfile != "" {
					cfg["ruleProfile"] = body.RuleProfile
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"config": cfg, "notice": UserNotice{Revision: 1, Message: "本机测试", Tone: "info", UpdatedAt: time.Now().UTC().Format(time.RFC3339), ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}})
		default:
			http.NotFound(w, r)
		}
	}))
	path := filepath.Join(dataDir, "fixture.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		server.Close()
		return "", nil, err
	}
	prevCA, hadCA := os.LookupEnv("SSL_CERT_FILE")
	_ = os.Setenv("SSL_CERT_FILE", path)
	delayRequests.Store(0)
	delayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/delivery" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		n := delayRequests.Add(1)
		if start := holdDelaysAfter.Load(); start != 0 {
			if n > start {
				<-r.Context().Done()
				return
			}
			time.Sleep(45 * time.Millisecond)
		} else {
			time.Sleep(2 * time.Millisecond)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	resetProbes := biz.WindowProbeFixture(server, delayServer.URL)
	cleanup := func() {
		releaseProbe()
		resetProbes()
		delayServer.Close()
		if hadCA {
			_ = os.Setenv("SSL_CERT_FILE", prevCA)
		} else {
			_ = os.Unsetenv("SSL_CERT_FILE")
		}
		server.Close()
	}
	checkSubscription = server.URL + "/sub"
	checkDestination = delayServer.URL + "/delivery"
	return server.URL, cleanup, nil
}

var checkSubscription, checkDestination string
var policyUnavailable atomic.Bool
var sameRequests, failedPolicies atomic.Int32

func verifyDelivery() bool {
	mode := os.Getenv("YOUYU_VERIFY_DELIVERY")
	return verifyWindow && !liveNetworkCheck && (mode == "1" || mode == "missing") && strings.HasPrefix(filepath.Base(dataDir), "youyu-window-")
}

var releaseProbe func()
var probeRequests, delayRequests, pendingSync, holdDelaysAfter atomic.Int32
var pauseSync, pauseSubscription atomic.Bool
var pendingSubscription atomic.Int32

func verifyProductWindow() {
	reportPath := os.Getenv("YOUYU_VERIFY_MOTION_REPORT")
	if filepath.IsAbs(reportPath) {
		// Keep the isolated window eligible for display frames without taking
		// keyboard focus when it shrinks behind a foreground application.
		desktop.main.SetVisibleOnAllWorkspaces(true)
		desktop.main.SetAlwaysOnTop(true)
		desktop.main.ShowInactive()
	}
	if err := checkProductWindow(); err != nil {
		fail(err)
		return
	}
	if os.Getenv("YOUYU_VERIFY_HIBERNATE") == "1" {
		if err := verifyHibernateCycles(); err != nil {
			fail(err)
			return
		}
	}
	if filepath.IsAbs(reportPath) {
		if err := checkProductMotion(reportPath); err != nil {
			fail(err)
			return
		}
	}
	fmt.Println("MyGo native checks passed: local startup, role isolation, mode switch, optional cloud, five pages, updates and keyboard focus")
	mygo.App.Quit()
}
func checkProductMotion(reportPath string) error {
	if os.Getenv("YOUYU_VERIFY_MOTION_THEME") == "dark" {
		mygo.Theme.SetSource(mygo.ThemeDark)
	} else {
		mygo.Theme.SetSource(mygo.ThemeLight)
	}
	w := desktop.main
	if _, err := nativeEval(w, `document.querySelector('.nav-list button').click();return true;`); err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		value, err := nativeEval(w, `return !!document.querySelector('.mode-strip') && document.visibilityState==='visible';`)
		return err == nil && value == true
	}); err != nil {
		return fmt.Errorf("motion fixture not visible: %w", err)
	}
	if err := checkFramePresentation(w, reportPath); err != nil {
		return err
	}
	fmt.Println("Native WebView frame checks passed")
	return nil
}

func hibernateCheckWindows() error {
	desktop.hibernateArmed.Store(true)
	_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
		desktop.hidePetLocked(false)
		desktop.hideNoticeLocked()
		desktop.hideMainLocked()
		return DesktopReply{}, nil
	})
	if err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		return desktop.mainWindow() == nil && desktop.petWindow() == nil && desktop.noticeWindow() == nil
	}); err != nil {
		return fmt.Errorf("windows did not hibernate: main=%v pet=%v notice=%v", desktop.mainWindow() != nil, desktop.petWindow() != nil, desktop.noticeWindow() != nil)
	}
	return nil
}

// WebKit reports document-relative time. A hosted Mac can spend much of
// the native deadline launching the WebContent process before that clock starts.
type reopenTiming struct {
	Shell, Frame, Painted, Now int
	Hidden                     *bool
}

func readReopenTiming(timing string) reopenTiming {
	var doc reopenTiming
	if json.Unmarshal([]byte(timing), &doc) != nil || doc.Hidden == nil || *doc.Hidden {
		return reopenTiming{}
	}
	return doc
}

func (doc reopenTiming) paintedInTime() bool {
	return doc.Painted > 0 && doc.Painted <= doc.Now && doc.Painted < 3000
}

func (doc reopenTiming) canConfirm() bool {
	// WebKit signals readiness after two animation frames. The first
	// permits a bounded wait but cannot satisfy the final check.
	return doc.Now < 3000 && (doc.paintedInTime() ||
		doc.Painted == 0 && doc.Shell > 0 && doc.Shell <= doc.Frame && doc.Frame <= doc.Now)
}

func verifyHibernateCycles() error {
	const cycles = 10
	if runtime.GOOS == "windows" {
		ok, err := nativeEval(desktop.mainWindow(), `
			localStorage.setItem('youyu:check:hibernate','0');
			return location.protocol === 'file:';`)
		if err != nil || ok != true {
			return fmt.Errorf("local WebView2 storage unavailable before hibernation: %v", err)
		}
	}
	released := observeWindowRelease(desktop.mainWindow())
	if err := hibernateCheckWindows(); err != nil {
		return err
	}
	if err := released(); err != nil {
		return err
	}
	time.Sleep(800 * time.Millisecond)
	fmt.Printf("HIBERNATED pid=%d\n", os.Getpid())

	// Recreate the pet from its tray action. Every hide must revoke the
	// native handle and release pixel buffers, timers, drag state and hit testing.
	for i := 0; i < 4; i++ {
		var window *petWindow
		_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
			desktop.showPetLocked(false)
			window = desktop.pet
			return DesktopReply{}, nil
		})
		if err != nil || window == nil {
			return fmt.Errorf("pet %d not created", i)
		}
		if err = nativeUntil(func() bool {
			var ready bool
			_, e := desktop.perform(context.Background(), func() (DesktopReply, error) {
				ready = desktop.pet == window && desktop.petReady && window.art != nil && window.NativeHandle() != 0 && desktop.hit.Width > 0
				return DesktopReply{}, nil
			})
			return e == nil && ready
		}); err != nil {
			return fmt.Errorf("pet %d surface missing: %w", i, err)
		}
		var menu *mygo.Window
		started := time.Now()
		_, err = desktop.perform(context.Background(), func() (DesktopReply, error) {
			saved := desktop.renderedTray
			if i%2 == 1 {
				name := "香港 HK-05 超长节点名 ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 精品线路"
				desktop.renderedTray = traySnapshotView{Status: "running", Mode: "rule", TUN: true, CurrentNode: name, CurrentDelay: 1293, Nodes: []trayNodeView{{Name: name, Delay: 1293}}}
			}
			desktop.handlePetInput(petInput{op: "petMenu", owner: window})
			desktop.renderedTray = saved
			mygo.RunOnMain(func() { menu = window.quick })
			return DesktopReply{}, nil
		})
		if err != nil || menu == nil || menu.Page() != nil || menu.NativeHandle() == 0 || !menu.IsVisible() || desktop.mainWindow() != nil {
			return fmt.Errorf("pet menu %d did not open as an isolated native panel: %v", i, err)
		}
		// A frame at the old size may still be presented just after a native resize.
		var width, height int
		if err := nativeUntil(func() bool {
			bounds := menu.Bounds()
			if i%2 == 1 && bounds.Height <= 265 {
				return false
			}
			raw, e := menu.CapturePage()
			if e != nil {
				return false
			}
			img, e := png.Decode(bytes.NewReader(raw))
			if e != nil {
				return false
			}
			width, height = img.Bounds().Dx(), img.Bounds().Dy()
			return width >= petMenuWidth-1 && height >= 120 && abs(width*bounds.Height-height*bounds.Width) <= 3*max(width, height)
		}); err != nil {
			return fmt.Errorf("menu frame %dx%d did not settle at %v: %w", width, height, menu.Bounds(), err)
		}
		fmt.Printf("Pet menu %d %dx%d, open and capture %s, focused=%t\n", i, width, height, time.Since(started), menu.IsFocused())
		if i == 2 && menu.IsFocused() {
			menu.Hide()
			if err := nativeUntil(menu.IsDestroyed); err != nil {
				return errors.New("menu retained on loss of focus")
			}
		}
		_, err = desktop.perform(context.Background(), func() (DesktopReply, error) {
			if i == 0 {
				desktop.setScreenLocked(true)
				if !menu.IsDestroyed() {
					return DesktopReply{}, errors.New("locked screen retained menu")
				}
				if !window.nextFrame.IsZero() || !window.nextAmbient.IsZero() || desktop.drawPet(time.Now()) {
					return DesktopReply{}, errors.New("locked screen retained active playback")
				}
				desktop.setScreenLocked(false)
				if desktop.pet != window || !desktop.petVisible || window.art == nil || desktop.screenLocked {
					return DesktopReply{}, errors.New("unlock lost the active companion")
				}
			}
			desktop.hidePetLocked(false)
			if desktop.pet != nil || desktop.petVisible || desktop.petReady || desktop.drag != nil || desktop.drop != nil || len(desktop.steps) > 0 || !desktop.fullscreen.next.IsZero() || window.NativeHandle() != 0 || window.art != nil || !window.nextFrame.IsZero() || !window.nextAmbient.IsZero() || desktop.hit.Width != 0 {
				return DesktopReply{}, errors.New("hidden pet retained a native surface, image, input or timer")
			}
			return DesktopReply{}, nil
		})
		if err != nil {
			return err
		}
		if !menu.IsDestroyed() || menu.NativeHandle() != 0 || slices.Contains(mygo.Windows(), menu) {
			return fmt.Errorf("pet menu %d retained after hide", i)
		}
	}
	fmt.Println("Pet native and sprite release passed: 4 cycles")
	var maxReopen, totalReopen time.Duration
	for i := 0; i < cycles; i++ {
		started := time.Now()
		_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
			desktop.showMain()
			// The first test window is kept above the desktop to avoid
			// WKWebView suspending paint. Hibernation destroys that window.
			if runtime.GOOS == "darwin" && desktop.main != nil {
				desktop.main.SetAlwaysOnTop(true)
			}
			return DesktopReply{}, nil
		})
		if err != nil {
			return fmt.Errorf("cycle %d showMain: %w", i+1, err)
		}
		created := time.Since(started)
		var phase string
		var painted time.Duration
		reopened := desktop.mainWindow()
		var confirmBy time.Time
		ready := func() bool {
			w := desktop.mainWindow()
			if w == nil {
				phase = "no window"
				return false
			}
			if w != reopened {
				phase = "window replaced"
				return false
			}
			if !w.IsVisible() {
				phase = "not visible"
				return false
			}
			if w.Opacity() != 1 {
				phase = "waiting for first paint"
				return false
			}
			if painted == 0 {
				painted = time.Since(started)
			}
			timeout := 15 * time.Second
			if !confirmBy.IsZero() {
				timeout = time.Until(confirmBy)
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			v, evalErr := w.Page().EvalContext(ctx, fmt.Sprintf(`(() => {
				if (!document.querySelector('.advanced-shell, .easy-power-button')) return 'missing shell';
				if (document.querySelector('.mac-mode-button:focus-visible')) return 'unexpected focus';
				return window.__youyuSmokeErrors.length === 0 ? 'ready '+window.__youyuStartup(%d) : 'renderer error';
			})()`, started.UnixMilli()))
			phase, _ = v.(string)
			if evalErr != nil {
				phase = "evaluation failed"
			}
			timing, ok := strings.CutPrefix(phase, "ready ")
			if ok && !confirmBy.IsZero() && !readReopenTiming(timing).paintedInTime() {
				phase = "missing or late document paint"
				return false
			}
			if ok {
				fmt.Printf("Document %d (ms): %s\n", i+1, timing)
			}
			return ok
		}
		if err := nativeUntil(ready); err != nil {
			var timing string
			if w := desktop.mainWindow(); w != nil {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				state, _ := w.Page().EvalContext(ctx, "window.__youyuStartup?.()")
				cancel()
				timing, _ = state.(string)
			}
			if runtime.GOOS == "darwin" && os.Getenv("GITHUB_ACTIONS") == "true" &&
				phase == "waiting for first paint" && readReopenTiming(timing).canConfirm() {
				fmt.Printf("Reopen %d: confirming native opacity after slow WebKit launch, document (ms) %s\n", i+1, timing)
				confirmBy = started.Add(5 * time.Second)
				if remaining := time.Until(confirmBy); remaining > 0 {
					err = nativeUntilFor(remaining, ready)
				}
			}
			if err != nil {
				return fmt.Errorf("cycle %d reopen failed: %s, created %v, visible at full opacity %v, document (ms) %s: %w", i+1, phase, created, painted, timing, err)
			}
		}
		elapsed := time.Since(started)
		fmt.Printf("Reopen %d: created=%dms visible=%dms checked=%dms\n", i+1, created.Milliseconds(), painted.Milliseconds(), elapsed.Milliseconds())
		totalReopen += elapsed
		if elapsed > maxReopen {
			maxReopen = elapsed
		}
		if runtime.GOOS == "windows" {
			// Check each last write in the next document, without a flush or delay.
			probe := fmt.Sprintf(`const key='youyu:check:hibernate', cycle=%d;
				if (localStorage.getItem(key) !== String(cycle)) return false;
				if (cycle+1 === %d) localStorage.removeItem(key);
				else localStorage.setItem(key,String(cycle+1));
				return true;`, i, cycles)
			if ok, err := nativeEval(desktop.mainWindow(), probe); err != nil || ok != true {
				return fmt.Errorf("cycle %d lost WebView2 storage: %v", i+1, err)
			}
		}
		if i == cycles-1 {
			released = observeWindowRelease(reopened)
		}
		_, err = desktop.perform(context.Background(), func() (DesktopReply, error) {
			if desktop.mainProbe != nil || !desktop.mainReady {
				return DesktopReply{}, errors.New("window did not release its readiness probe")
			}
			desktop.hideMainLocked()
			return DesktopReply{}, nil
		})
		if err != nil {
			return fmt.Errorf("cycle %d hideMain: %w", i+1, err)
		}
		if err := nativeUntil(func() bool { return desktop.mainWindow() == nil }); err != nil {
			return fmt.Errorf("cycle %d did not re-hibernate: %w", i+1, err)
		}
	}
	if err := released(); err != nil {
		return err
	}
	fmt.Printf("Hibernate passed: %d cycles, avg_reopen_ms=%d, max_reopen_ms=%d\n",
		cycles, (totalReopen / cycles).Milliseconds(), maxReopen.Milliseconds())
	return nil
}

func checkInitialSize(w *mygo.Window, mode string) error {
	frame, content := w.Bounds(), w.ContentBounds()
	width, height := readMainMinSize(w)
	wantWidth, wantHeight := desktop.mainModeSize(mode)
	area := mygo.Screen.DisplayMatching(content).WorkArea
	if abs(width-frame.Width) > 1 || abs(height-frame.Height) > 1 || abs(content.Width-min(wantWidth, area.Width)) > 1 || abs(content.Height-min(wantHeight, area.Height)) > 1 {
		return fmt.Errorf("%s: content %+v, frame %+v, minimum %dx%d", mode, content, frame, width, height)
	}
	fmt.Printf("%s content=%dx%d frame=%dx%d minimum=%dx%d\n", mode, content.Width, content.Height, frame.Width, frame.Height, width, height)
	return nil
}

// Full screen can switch macOS Spaces. Only exercise it on an explicitly
// selected test desktop. Wait for native transitions, not just style flags.
func checkExpandedModes(w *mygo.Window, check func(string, string) error, until func(string) error) error {
	if runtime.GOOS == "darwin" {
		w.SetAlwaysOnTop(false)
		defer w.SetAlwaysOnTop(true)
		w.Show()
		w.Focus()
	}
	viewport := func(b mygo.Rectangle) error {
		// The Windows client rectangle rounds physical pixels to DIPs.
		tolerance := 0
		if runtime.GOOS == "windows" {
			tolerance = 1
		}
		return until(fmt.Sprintf(`
			const root = document.getElementById('root');
			const surface = document.querySelector('.main-surface').getBoundingClientRect();
			return Math.abs(innerWidth-%d)<=%d && Math.abs(innerHeight-%d)<=%d &&
				Math.abs(surface.right-innerWidth)<=1 && Math.abs(surface.bottom-innerHeight)<=1 &&
				!document.documentElement.dataset.youyuViewport && Number(getComputedStyle(root).opacity)>=0.99 &&
				getComputedStyle(root).pointerEvents !== 'none';`, b.Width, tolerance, b.Height, tolerance))
	}
	original := w.ContentBounds()
	for _, mode := range []string{"easy", "advanced"} {
		var entered, left atomic.Bool
		full := mode == "easy"
		if full {
			defer w.OnEnterFullScreen(func() { entered.Store(true) })()
			defer w.OnLeaveFullScreen(func() { left.Store(true) })()
			w.SetFullScreen(true)
		} else {
			defer w.OnMaximize(func() { entered.Store(true) })()
			defer w.OnUnmaximize(func() { left.Store(true) })()
			w.Maximize()
		}
		if err := nativeUntil(func() bool {
			return entered.Load() && (full && w.IsFullScreen() || !full && w.IsMaximized())
		}); err != nil {
			return fmt.Errorf("expand before %s: %+v event=%t full=%t maximized=%t: %w", mode, w.ContentBounds(), entered.Load(), w.IsFullScreen(), w.IsMaximized(), err)
		}
		expanded := w.ContentBounds()
		if err := viewport(expanded); err != nil {
			return fmt.Errorf("expanded viewport did not match %+v: %w", expanded, err)
		}
		if err := check("change expanded mode", `document.querySelector(".mac-mode-button").click();return true;`); err != nil {
			return err
		}
		if err := until(fmt.Sprintf(`return !document.documentElement.dataset.youyuTransition && document.documentElement.dataset.youyuMode===%q;`, mode)); err != nil || w.ContentBounds() != expanded {
			return fmt.Errorf("expanded %s changed size or did not settle: %v, %+v -> %+v", mode, err, expanded, w.ContentBounds())
		}
		if full {
			w.SetFullScreen(false)
		} else {
			w.Unmaximize()
		}
		width, height := original.Width, original.Height
		if mode == "easy" {
			width, height = desktop.mainModeSize("easy")
		}
		if err := nativeUntil(func() bool {
			if !left.Load() {
				return false
			}
			var restored bool
			_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
				b := w.ContentBounds()
				restored = desktop.modeBeforeExpand == "" && abs(b.Width-width) <= 1 && abs(b.Height-height) <= 1
				return DesktopReply{}, nil
			})
			return err == nil && restored
		}); err != nil {
			var saved mygo.Rectangle
			var pending string
			_, _ = desktop.perform(context.Background(), func() (DesktopReply, error) {
				saved, pending = desktop.advancedBounds, desktop.modeBeforeExpand
				return DesktopReply{}, nil
			})
			minW, minH := readMainMinSize(w)
			return fmt.Errorf("restore %s: original %+v expanded %+v now %+v min %dx%d saved %+v left=%t pending=%q: %w",
				mode, original, expanded, w.ContentBounds(), minW, minH, saved, left.Load(), pending, err)
		}
		if err := viewport(w.ContentBounds()); err != nil {
			return fmt.Errorf("restored viewport did not match %+v: %w", w.ContentBounds(), err)
		}
		if err := checkInitialSize(w, mode); err != nil {
			return err
		}
	}
	b := w.ContentBounds()
	if abs(b.X-original.X) > 1 || abs(b.Y-original.Y) > 1 || abs(b.Width-original.Width) > 1 || abs(b.Height-original.Height) > 1 {
		return fmt.Errorf("lost professional bounds: %+v -> %+v", original, b)
	}
	fmt.Println("Native mode changes survived full screen and maximization")
	return nil
}

func checkProductWindow() error {
	w := desktop.main
	until := func(body string) error {
		return nativeUntil(func() bool { v, e := nativeEval(w, body); return e == nil && v == true })
	}
	if err := nativeUntilFor(12*time.Second, func() bool {
		v, e := nativeEval(w, `return !!document.querySelector('.easy-power-button') && !!window.youyu && document.documentElement.classList.contains('youyu-desktop');`)
		return e == nil && v == true
	}); err != nil {
		state, e := nativeEval(w, `return {ready:document.readyState,timing:window.__youyuStartup?.(),title:document.querySelector("h1")?.textContent,bridge:!!window.mygo,api:!!window.youyu,errors:window.__youyuSmokeErrors,width:innerWidth,height:innerHeight,origin:location.origin};`)
		return fmt.Errorf("local home did not load: %v (%v)", state, e)
	}
	check := func(label, body string) error {
		v, e := nativeEval(w, body)
		if e != nil || v != true {
			return fmt.Errorf("%s: %v %v", label, v, e)
		}
		return nil
	}
	if err := check("first launch", `const s=await window.youyu.getSnapshot();return s.status==='stopped'&&!s.trafficIdentity&&!s.subscriptionUrl&&s.nodes.length===0&&!s.cloudEnabled&&!document.querySelector('.registration-form,.version-chip,.cloud-panel')&&document.querySelector('.easy-power-button').getBoundingClientRect().bottom<=innerHeight && window.__youyuSmokeErrors.length===0;`); err != nil {
		return err
	}
	if other := desktop.notice; other != nil {
		v, err := nativeEval(other, `try{await window.mygo.call('Business.Invoke','getSnapshot',[],0);return false}catch{return true}`)
		if err != nil || v != true {
			return fmt.Errorf("window permission: %v %v", v, err)
		}
	}
	// A fully occluded WKWebView sets document.hidden and suspends updates.
	// Keep this disposable UI visible even when it shrinks to compact mode.
	if runtime.GOOS == "darwin" {
		w.SetAlwaysOnTop(true)
	}
	w.ShowInactive()
	// DOM presence precedes first paint. Switching modes too early removes
	// the icon WebView2 observes, so recovery would replace an unready window
	// instead of reloading the same one. Require the actual host signal.
	if err := nativeUntil(func() bool {
		var ready bool
		_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
			ready = desktop.main == w && desktop.mainReady
			return DesktopReply{}, nil
		})
		return err == nil && ready
	}); err != nil {
		state, _ := nativeEval(w, `return {ready:document.readyState,timing:window.__youyuStartup?.(),errors:window.__youyuSmokeErrors,visibility:document.visibilityState};`)
		return fmt.Errorf("initial window did not report first paint: %w %+v", err, state)
	}
	// Hold the paint acknowledgement while a tray change races the initial read.
	if err := check("subscribe during paint", `window.__paintChanges=[];window.__offPaint=window.mygo.on('youyu:changed',v=>window.__paintChanges.push(v));return true;`); err != nil {
		return err
	}
	if _, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
		desktop.mainReady = false
		desktop.notifySnapshot(0)
		desktop.notifySnapshot(1)
		desktop.rendererReady(true)
		return DesktopReply{}, nil
	}); err != nil {
		return err
	}
	if err := until(`return window.__paintChanges.includes(0);`); err != nil {
		return fmt.Errorf("lost snapshot change before first paint: %w", err)
	}
	if err := check("coalesce changes during paint", `window.__offPaint();const changes=window.__paintChanges;delete window.__offPaint;delete window.__paintChanges;return changes.length===1&&changes[0]===0;`); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" && os.Getenv("YOUYU_VERIFY_EXPANDED") == "1" {
		w.Show()
		w.Focus()
		if err := until(`return document.hasFocus();`); err != nil {
			return fmt.Errorf("initial keyboard focus: %w", err)
		}
		if err := check("neutral initial focus", `return document.activeElement === document.body;`); err != nil {
			return err
		}
	}
	if os.Getenv("YOUYU_VERIFY_CAPTURE") == "1" {
		info, err := nativeEval(w, `return {platform:window.mygo.platform,platformAttribute:document.documentElement.dataset.platform,right:getComputedStyle(document.documentElement).getPropertyValue("--mygo-titlebar-inset-right"),mode:document.querySelector(".mac-mode-button").getBoundingClientRect().x,width:innerWidth,height:innerHeight,dpr:devicePixelRatio};`)
		if err != nil {
			return err
		}
		fmt.Printf("Window metrics: %+v, content %+v, frame %+v\n", info, w.ContentBounds(), w.Bounds())
	}
	capture := func(name string) error {
		// Check actual WebKit/WebView2 layout even when no PNGs are requested.
		// All six short fixture states fit the supported desktop viewport.
		switch name {
		case "cloud", "register", "account", "device", "switch", "config":
			result, err := nativeEval(w, `
				const main = document.querySelector('.main-surface');
				const panel = document.querySelector('.settings-panel');
				const tab = document.querySelector('.settings-cloud-tab');
				if (!main || !panel || !tab) return 'missing cloud tab';
				const dx = panel.scrollWidth - panel.clientWidth;
				const dy = panel.scrollHeight - panel.clientHeight;
				const m = main.getBoundingClientRect();
				const box = panel.getBoundingClientRect();
				if (dx > 1 || dy > 2 || box.left < m.left - 1 || box.top < m.top - 1 || box.right > m.right + 1 || box.bottom > m.bottom + 1)
					return [innerWidth, innerHeight, dx, dy].join(',');
				return 'ok';`)
			if err != nil || result != "ok" {
				return fmt.Errorf("%s cloud tab layout (width,height,overflow x,y): %v %v", name, result, err)
			}
		}
		if os.Getenv("YOUYU_VERIFY_CAPTURE") != "1" {
			return nil
		}
		time.Sleep(400 * time.Millisecond)
		return screenshot(w, "product-"+name)
	}
	if err := checkInitialSize(w, "easy"); err != nil {
		return err
	}
	if err := capture("easy"); err != nil {
		return err
	}
	if err := checkFirstUse(w, check, until); err != nil {
		return err
	}
	if err := check("mode button", `document.querySelector('.mac-mode-button').click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.advanced-shell')&&!document.documentElement.dataset.youyuTransition;`); err != nil {
		state, _ := nativeEval(w, `return {mode:document.documentElement.dataset.youyuMode,transition:document.documentElement.dataset.youyuTransition,visibility:document.visibilityState,size:[innerWidth,innerHeight],advanced:!!document.querySelector('.advanced-shell'),errors:window.__youyuSmokeErrors};`)
		return fmt.Errorf("professional layout did not settle: %v (native bounds %+v)", state, w.ContentBounds())
	}
	if runtime.GOOS == "darwin" {
		if err := until(`const layer=document.querySelector('.advanced-shell .mac-material');
			if (!layer || layer.querySelector('canvas')) return false;
			const r=layer.getBoundingClientRect();
			return r.width > 1 && r.height > 1;`); err != nil {
			return fmt.Errorf("native CSS material layer did not mount after presentation: %w", err)
		}
	}
	if err := checkInitialSize(w, "advanced"); err != nil {
		return err
	}
	if os.Getenv("YOUYU_VERIFY_EXPANDED") == "1" {
		if err := checkExpandedModes(w, check, until); err != nil {
			return err
		}
	}
	if os.Getenv("YOUYU_VERIFY_HIBERNATE") == "1" {
		before := w.ContentBounds()
		if err := check("prepare reload", `window.__beforeReload=true;return true;`); err != nil {
			return err
		}
		desktop.action(func() { desktop.recoverWindow(w, false) })
		if err := until(`return !window.__beforeReload && !!document.querySelector(".advanced-shell .version-chip") && window.__youyuSmokeErrors.length===0;`); err != nil || w.ContentBounds() != before {
			return fmt.Errorf("professional window changed on reload: %v, %+v -> %+v", err, before, w.ContentBounds())
		}
		fmt.Printf("Professional reload retained %+v\n", before)
	}
	if verifyDelivery() {
		if err := until(`const totalRow=document.querySelector('.traffic-viz-row[data-traffic-scope="累计"]');const down=totalRow?.querySelector('.traffic-viz-value.is-down')?.textContent?.trim();const up=totalRow?.querySelector('.traffic-viz-value.is-up')?.textContent?.trim();return down==='↓ 49B'&&up==='↑ 37B';`); err != nil {
			return fmt.Errorf("recovered local usage missing on dashboard: %w", err)
		}
		saved, _ := filepath.Glob(filepath.Join(dataDir, "local-usage.json.damaged-*"))
		missing := os.Getenv("YOUYU_VERIFY_DELIVERY") == "missing"
		if (!missing && len(saved) != 1) || (missing && len(saved) != 0) {
			return errors.New("incorrect preservation of the original usage file")
		}
		fmt.Printf("Delivery: recovered local usage 37B / 49B including delta on dashboard, missing=%t archived_originals=%d\n", missing, len(saved))
	}
	if err := capture("home"); err != nil {
		return err
	}
	if err := check("private entry", `const b=document.querySelector(".version-chip");b.focus();for(let i=0;i<6;i++)b.click();if(document.querySelector(".settings-cloud-tab"))return false;b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".settings-cloud-tab");`); err != nil {
		return fmt.Errorf("cloud tab did not open: %w", err)
	}
	if err := check("unified cloud tab", `const tab=document.querySelector('.settings-cloud-tab');
        return !!tab && !document.querySelector('dialog') &&
            !tab.querySelector('form') && !Array.from(document.querySelectorAll('.settings-panel button')).some(b=>b.textContent==="同步");`); err != nil {
		return err
	}
	if err := capture("cloud"); err != nil {
		return err
	}
	if err := check("opt in", `const b=document.querySelector(".settings-cloud-tab .wide-button"); if (b?.textContent!=="启用") return false; b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.activeElement===document.querySelector('.registration-form input[name="name"]') && !!document.activeElement;`); err != nil {
		return err
	}
	if err := capture("register"); err != nil {
		return err
	}
	if err := check("submit form", `
const change=(name,value)=>{const field=document.querySelector('input[name="'+name+'"]'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(field,value);field.dispatchEvent(new Event('input',{bubbles:true}));};
change('name','本机验收');change('device-name','隔离测试机'); change('registration-passphrase','local-test-only');
await new Promise(r=>setTimeout(r,20));document.querySelector('button[type="submit"]').click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.cloud-account');`); err != nil {
		return fmt.Errorf("activation did not show the cloud account")
	}
	if err := check("registered snapshot", `const s=await window.youyu.getSnapshot();return s.trafficIdentity.name==='本机验收'&&s.trafficIdentity.deviceName==='隔离测试机'&&s.remoteConfigReady===true&&s.status==='stopped';`); err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		notice := desktop.noticeWindow()
		if notice == nil {
			return false
		}
		v, err := nativeEval(notice, `return document.querySelector(".desktop-notice-root")?.textContent.includes("本机测试")`)
		return err == nil && v == true
	}); err != nil {
		return fmt.Errorf("native cloud notice missing: %w", err)
	}
	if err := check("reject renderer-authored notice", `try{await window.mygo.call("Desktop.Invoke","publishNotice",{});return false}catch{return true}`); err != nil {
		return err
	}
	if err := capture("account"); err != nil {
		return err
	}
	if err := check("sync in cloud panel", `const b=document.querySelector(".cloud-actions .wide-button");if (b?.textContent!=="同步")return false; b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.querySelector(".cloud-status")?.textContent==="已同步";`); err != nil {
		return fmt.Errorf("manual sync failed: %w", err)
	}
	{
		if err := checkManagedConfig(check, until, capture); err != nil {
			return err
		}
		pauseSync.Store(true)
		if err := check("slow sync", `const b=document.querySelector(".cloud-actions .wide-button:enabled");b.click();return true;`); err != nil {
			return err
		}
		if err := nativeUntil(func() bool { return pendingSync.Load() > 0 }); err != nil {
			return fmt.Errorf("sync did not reach loopback: %w", err)
		}
		if err := check("disable during sync", `const b=document.querySelector(".cloud-actions button");
if (b.disabled || b.textContent!=="停用" || !document.querySelector(".cloud-actions .wide-button:disabled")) return false;
b.click();return true;`); err != nil {
			return err
		}
		if err := until(`const s=await window.youyu.getSnapshot();return !s.cloudEnabled&&!s.trafficIdentity&&!s.userNotice&&!s.remoteSubscriptionUrl&&!document.querySelector(".settings-cloud-tab")&&!!document.querySelector(".settings-general-tab")`); err != nil {
			return fmt.Errorf("did not restore local profile: %w", err)
		}
		pauseSync.Store(false)
		if err := nativeUntil(func() bool { return pendingSync.Load() == 0 }); err != nil {
			return fmt.Errorf("sync request remained open: %w", err)
		}
	}
	{
		if err := nativeUntil(func() bool {
			notice := desktop.noticeWindow()
			if notice == nil {
				return true
			}
			v, err := nativeEval(notice, `return !document.querySelector(".desktop-notice-root")?.textContent.includes("本机测试")`)
			return err == nil && v == true && !notice.IsVisible()
		}); err != nil {
			return fmt.Errorf("disabled notice persisted: %w", err)
		}
	}
	for _, label := range []string{"节点", "连接", "测试", "桌宠", "设置"} {
		title := label
		if label == "桌宠" {
			title = "桌宠预览"
		}
		if err := check(label, fmt.Sprintf(`const b=Array.from(document.querySelectorAll('.nav-list button')).find(x=>x.textContent.trim()===%q);b.focus();b.click();return document.activeElement===b;`, label)); err != nil {
			return err
		}
		if err := until(fmt.Sprintf(`return document.querySelector('.main-surface .workspace-header h1')?.textContent===%q;`, title)); err != nil {
			return fmt.Errorf("failed to route to %s", label)
		}
		if err := capture(label); err != nil {
			return err
		}
		if label == "测试" {
			if err := check("tco service row", `return Array.from(document.querySelectorAll('.test-service-name')).some(el=>el.textContent.trim()==='t.co 短链');`); err != nil {
				return err
			}
		}
	}
	if err := check("local settings", `
const tabs=Array.from(document.querySelectorAll('.settings-tabs button[role="tab"]'));
if(tabs.length!==3) return false;
if(Array.from(document.querySelectorAll(".settings-panel button")).some(b=>b.textContent==="同步")) return false;
tabs[2].click();
return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.settings-network-tab [role="switch"][aria-label="TUN 模式"]');`); err != nil {
		return fmt.Errorf("local settings TUN control missing: %w", err)
	}
	if updatePublicKey == "" {
		if err := check("local update channel", fmt.Sprintf(`const s=await window.youyu.checkForUpdates();return s.update.updateChannel===%q&&s.update.message==='此本机版本使用手动更新';`, biz.UpdateChannel())); err != nil {
			return err
		}
	}
	if os.Getenv("YOUYU_VERIFY_MOTION_REPORT") == "" {
		if err := verifyCoreRecovery(check, until); err != nil {
			return err
		}
	}
	if verifyDelivery() {
		if err := checkDeliveryWindow(check, until); err != nil {
			return err
		}
	}
	if err := check("bandwidth api exposed", `return typeof window.youyu.testNodeBandwidth==='function';`); err != nil {
		return err
	}
	return check("runtime errors", `return window.__youyuSmokeErrors.length===0;`)
}
