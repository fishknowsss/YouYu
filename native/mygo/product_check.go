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
// ephemeral profile. Its TLS endpoints and diagnostics are loopback-only.
func configureWindowFixture() (func(), error) {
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
				return nil, err
			}
		}
	}
	var server *httptest.Server
	gate := make(chan struct{})
	releaseProbe = sync.OnceFunc(func() { close(gate) })
	probeRequests.Store(0)
	server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/probe/") {
			probeRequests.Add(1)
			switch r.URL.Path {
			case "/probe/cloudflare":
				fmt.Fprint(w, "ip=2001:db8:1234:5678:9abc:def0:1234:abcd\nloc=JP\ncolo=NRT\n")
				return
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
		default:
			http.NotFound(w, r)
		}
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	path := filepath.Join(dataDir, "fixture.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		server.Close()
		return nil, err
	}
	prevCA, hadCA := os.LookupEnv("SSL_CERT_FILE")
	_ = os.Setenv("SSL_CERT_FILE", path)
	delayRequests.Store(0)
	delayServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open" {
			fmt.Fprintln(w, "local window fixture")
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(40 * time.Second):
			}
			return
		}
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
	return cleanup, nil
}

var checkSubscription, checkDestination string
var sameRequests atomic.Int32

func verifyDelivery() bool {
	mode := os.Getenv("YOUYU_VERIFY_DELIVERY")
	return verifyWindow && !liveNetworkCheck && (mode == "1" || mode == "missing") && strings.HasPrefix(filepath.Base(dataDir), "youyu-window-")
}

var releaseProbe func()
var probeRequests, delayRequests, holdDelaysAfter atomic.Int32
var pauseSubscription atomic.Bool
var pendingSubscription atomic.Int32

func verifyProductWindow() {
	reportPath := os.Getenv("YOUYU_VERIFY_MOTION_REPORT")
	if runtime.GOOS == "darwin" || filepath.IsAbs(reportPath) {
		pinCheckWindow(desktop.main)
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
	fmt.Println("MyGo native checks passed: local startup, role isolation, mode switch, seven pages, updates and keyboard focus")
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
	if err := nativePageUntil(func(ctx context.Context) bool {
		value, err := nativeEvalContext(ctx, w, `return !!document.querySelector('.mode-strip') && document.visibilityState==='visible';`)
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

// Expanded checks exercise rapid reopening. Standalone WebKit checks also
// require native deallocation before creating each new window.
func observeReopenRelease(w *mygo.Window, last bool) func() error {
	if last || (runtime.GOOS == "darwin" && os.Getenv("YOUYU_VERIFY_EXPANDED") != "1") {
		return observeWindowRelease(w)
	}
	return func() error { return nil }
}

func hibernateCheckWindows() error {
	desktop.hibernateArmed.Store(true)
	_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
		desktop.hidePetLocked(false)
		desktop.hideMainLocked()
		return DesktopReply{}, nil
	})
	if err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		return desktop.mainWindow() == nil && desktop.petWindow() == nil
	}); err != nil {
		return fmt.Errorf("windows did not hibernate: main=%v pet=%v", desktop.mainWindow() != nil, desktop.petWindow() != nil)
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

func (doc reopenTiming) canConfirm(phase string, awaitingReveal bool) bool {
	if doc.Now >= 3000 {
		return false
	}
	switch phase {
	case "waiting for first paint":
		// A first animation frame permits a bounded wait but cannot pass the final check.
		return doc.paintedInTime() || doc.Painted == 0 && doc.Shell > 0 && doc.Shell <= doc.Frame && doc.Frame <= doc.Now
	case "deadline exceeded":
		// AppKit restored opacity at the deadline, before the first document check.
		return awaitingReveal && doc.paintedInTime()
	}
	return false
}

func reopenCheckWindow() (*mygo.Window, <-chan struct{}, error) {
	var w *mygo.Window
	var revealed chan struct{}
	_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
		desktop.showMain()
		w = desktop.main
		if w == nil {
			return DesktopReply{}, errors.New("window did not reopen")
		}
		if runtime.GOOS == "darwin" {
			if !desktop.mainReady {
				revealed = make(chan struct{})
				verification.revealed = revealed
			}
			pinCheckWindow(w)
			if os.Getenv("GITHUB_ACTIONS") == "true" {
				w.Focus()
			}
		}
		return DesktopReply{}, nil
	})
	return w, revealed, err
}

// Avoid synchronous AppKit queries on every tick while WebKit starts.
// The signal only wakes the check. Verify the actual window before evaluating.
func reopenPhase(ctx context.Context, w *mygo.Window, revealed <-chan struct{}) string {
	if revealed != nil {
		select {
		case <-revealed:
		case <-ctx.Done():
		}
	}
	switch {
	case w == nil:
		return "no window"
	case desktop.mainWindow() != w:
		return "window replaced"
	case !w.IsVisible():
		return "not visible"
	case w.Opacity() != 1:
		return "waiting for first paint"
	case ctx.Err() != nil:
		return "deadline exceeded"
	}
	return ""
}

func reopenDiagnostic(w *mygo.Window, started time.Time) string {
	if w == nil || desktop.mainWindow() != w {
		return "window unavailable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return documentTiming(w.Page().EvalContext(ctx, fmt.Sprintf("window.__youyuStartup?.(%d)", started.UnixMilli())))
}

func documentTiming(state any, err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "evaluation timed out"
	}
	if err != nil {
		return "evaluation failed"
	}
	timing, _ := state.(string)
	if timing == "" {
		return "startup probe missing"
	}
	return timing
}

// WebView2 can report navigation even if the script evaluator never answers.
func observeReload(page *mygo.Page, started time.Time) func() {
	if runtime.GOOS != "windows" {
		return func() {}
	}
	committed := page.OnDidNavigate(func(url string) {
		fmt.Printf("WebView2 reload committed after %v, local file=%t\n", time.Since(started), strings.HasPrefix(url, "file:///"))
	})
	ready := page.OnDOMReady(func() {
		fmt.Printf("WebView2 reload DOM ready after %v\n", time.Since(started))
	})
	failed := page.OnDidFailLoad(func(err *mygo.LoadError) {
		fmt.Printf("WebView2 reload failed after %v, code=%d\n", time.Since(started), err.Code)
	})
	return func() {
		committed()
		ready()
		failed()
	}
}

func verifyHibernateCycles() error {
	const cycles = 10
	w := desktop.mainWindow()
	// A freshly centered window must not pass a position restoration check.
	placement := mainContentBounds(w)
	screens := desktopDisplays()
	area := chooseDisplay(screens, windowMonitor(w), "", placement).WorkArea
	if runtime.GOOS == "darwin" {
		for _, screen := range screens {
			other := screen.WorkArea
			if other != area && other.Width > placement.Width && other.Height > placement.Height {
				area = other
				break
			}
		}
	}
	placement.X = area.X + (area.Width-placement.Width)/4
	placement.Y = area.Y + (area.Height-placement.Height)/3
	setMainContentBounds(w, placement)
	if runtime.GOOS == "windows" {
		ok, err := nativeEval(w, `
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
			return fmt.Errorf("menu %d frame %dx%d did not settle at %v (closed=%t focused=%t): %w", i, width, height, menu.Bounds(), menu.IsDestroyed(), menu.IsFocused(), err)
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
		reopened, revealed, err := reopenCheckWindow()
		if err != nil {
			return fmt.Errorf("cycle %d showMain: %w", i+1, err)
		}
		created := time.Since(started)
		var phase string
		var painted time.Duration
		confirming := false
		ready := func(ctx context.Context) bool {
			if phase = reopenPhase(ctx, reopened, revealed); phase != "" {
				return false
			}
			if painted == 0 {
				painted = time.Since(started)
			}
			v, evalErr := reopened.Page().EvalContext(ctx, fmt.Sprintf(`(() => {
				if (!document.querySelector('.advanced-shell, .easy-power-button')) return 'missing shell';
				if (document.querySelector('.mac-mode-button:focus-visible')) return 'unexpected focus';
				return window.__youyuSmokeErrors.length === 0 ? 'ready '+window.__youyuStartup(%d) : 'renderer error';
			})()`, started.UnixMilli()))
			phase, _ = v.(string)
			if evalErr != nil {
				phase = "evaluation failed"
			}
			timing, ok := strings.CutPrefix(phase, "ready ")
			if ok && confirming && !readReopenTiming(timing).paintedInTime() {
				phase = "missing or late document paint"
				return false
			}
			if ok {
				fmt.Printf("Document %d (ms): %s\n", i+1, timing)
			}
			return ok
		}
		if err := nativeBy(started.Add(3*time.Second), ready); err != nil {
			timing := reopenDiagnostic(reopened, started)
			if runtime.GOOS == "darwin" && os.Getenv("GITHUB_ACTIONS") == "true" &&
				readReopenTiming(timing).canConfirm(phase, revealed != nil && painted == 0) {
				fmt.Printf("Reopen %d: confirming native opacity after slow WebKit launch (%s), document (ms) %s\n", i+1, phase, timing)
				confirming = true
				err = nativeBy(started.Add(5*time.Second), ready)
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
		if got := mainContentBounds(reopened); got != placement {
			return fmt.Errorf("cycle %d restored %+v, want %+v", i+1, got, placement)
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
		if i == cycles-1 && os.Getenv("YOUYU_VERIFY_EXPANDED") == "1" {
			if err := checkWindowControls(reopened); err != nil {
				return fmt.Errorf("recreated main window: %w", err)
			}
		}
		released := observeReopenRelease(reopened, i == cycles-1)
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
		if err := released(); err != nil {
			return fmt.Errorf("cycle %d release: %w", i+1, err)
		}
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
	minW, minH := frame.Width, frame.Height
	if runtime.GOOS == "windows" && mode == "advanced" {
		minW = frame.Width - content.Width + min(380, content.Width)
		minH = frame.Height - content.Height + min(420, content.Height)
	}
	if abs(width-minW) > 1 || abs(height-minH) > 1 || abs(content.Width-min(wantWidth, area.Width)) > 1 || abs(content.Height-min(wantHeight, area.Height)) > 1 {
		return fmt.Errorf("%s: content %+v, frame %+v, minimum %dx%d", mode, content, frame, width, height)
	}
	fmt.Printf("%s content=%dx%d frame=%dx%d minimum=%dx%d\n", mode, content.Width, content.Height, frame.Width, frame.Height, width, height)
	return nil
}

func checkWindowControls(w *mygo.Window) error {
	before, zoomed := w.ContentBounds(), w.IsMaximized()
	if err := checkNativeWindowControls(w); err != nil {
		return err
	}
	if !w.IsMovable() || !w.IsMinimizable() || !w.IsClosable() || !w.IsResizable() {
		return errors.New("standard window controls disabled")
	}
	ok, err := nativeEval(w, `const bar=document.querySelector('.mac-titlebar');
 if(!bar||getComputedStyle(bar).getPropertyValue('--app-region').trim()!=='drag')return false;
 const click=new MouseEvent('mousedown',{detail:2,button:0,bubbles:true,cancelable:true});
 if(bar.dispatchEvent(click))return false;
 await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
 return true;`)
	if err != nil || ok != true || w.ContentBounds() != before || w.IsMaximized() != zoomed || w.IsFullScreen() || w.IsMaximizable() {
		return fmt.Errorf("titlebar zoom guard: drag=%v %v, bounds %+v -> %+v", ok, err, before, w.ContentBounds())
	}
	fmt.Printf("Native maximize and full screen disabled, double-click retained %dx%d\n", before.Width, before.Height)
	return nil
}

func mainPainted(ctx context.Context, w *mygo.Window) bool {
	var ready bool
	_, err := desktop.perform(ctx, func() (DesktopReply, error) {
		ready = desktop.main == w && desktop.mainReady
		return DesktopReply{}, nil
	})
	return err == nil && ready
}

func checkProductWindow() error {
	w := desktop.main
	until := func(body string) error {
		return nativePageUntil(func(ctx context.Context) bool {
			v, e := nativeEvalContext(ctx, desktop.mainWindow(), body)
			return e == nil && v == true
		})
	}
	opened := time.Now()
	if err := nativeBy(opened.Add(12*time.Second), func(ctx context.Context) bool {
		v, e := nativeEvalContext(ctx, w, `return !!document.querySelector('.easy-power-button') && !!window.youyu && document.documentElement.classList.contains('youyu-desktop');`)
		return e == nil && v == true
	}); err != nil {
		state, e := nativeEval(w, fmt.Sprintf(`return {ready:document.readyState,timing:window.__youyuStartup?.(%d),title:document.querySelector("h1")?.textContent,bridge:!!window.mygo,api:!!window.youyu,errors:window.__youyuSmokeErrors,width:innerWidth,height:innerHeight,origin:location.origin};`, opened.UnixMilli()))
		return fmt.Errorf("local home did not load after %v: %v (%v)", time.Since(opened), state, e)
	}
	if runtime.GOOS == "windows" {
		timing, err := nativeEval(w, fmt.Sprintf("return window.__youyuStartup?.(%d);", opened.UnixMilli()))
		fmt.Printf("Initial window after %v, document (ms) %v (%v)\n", time.Since(opened), timing, err)
	}
	check := func(label, body string) error {
		v, e := nativeEval(desktop.mainWindow(), body)
		if e != nil || v != true {
			return fmt.Errorf("%s: %v %v", label, v, e)
		}
		return nil
	}
	if err := check("first launch", `const s=await window.youyu.getSnapshot();return s.status==='stopped'&&!s.subscriptionUrl&&s.nodes.length===0&&!document.querySelector('.registration-form,.version-chip,.cloud-panel')&&document.querySelector('.easy-power-button').getBoundingClientRect().bottom<=innerHeight && window.__youyuSmokeErrors.length===0;`); err != nil {
		return err
	}
	if runtime.GOOS != "darwin" {
		w.ShowInactive()
	}
	// DOM presence precedes first paint. Switching modes too early removes
	// the icon WebView2 observes, so recovery would replace an unready window
	// instead of reloading the same one. Require the actual host signal.
	if err := nativePageUntil(func(ctx context.Context) bool { return mainPainted(ctx, w) }); err != nil {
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
	if os.Getenv("YOUYU_VERIFY_EXPANDED") == "1" {
		if err := checkWindowControls(w); err != nil {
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
	// Reduced motion skips the ink animation, but fitting the workspace
	// still waits for the final browser resize before sampling the header.
	if err := until(`const d=document.documentElement.dataset;
return !!document.querySelector('.advanced-shell') && !d.youyuTransition && !('youyuResizing' in d);`); err != nil {
		state, _ := nativeEval(w, `return {mode:document.documentElement.dataset.youyuMode,transition:document.documentElement.dataset.youyuTransition,resizing:'youyuResizing' in document.documentElement.dataset,visibility:document.visibilityState,size:[innerWidth,innerHeight],advanced:!!document.querySelector('.advanced-shell'),errors:window.__youyuSmokeErrors};`)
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
		if err := checkWindowControls(w); err != nil {
			return err
		}
		if err := checkPlatformLayout(w); err != nil {
			return err
		}
	}
	if os.Getenv("YOUYU_VERIFY_HIBERNATE") == "1" {
		before := w.ContentBounds()
		if err := check("prepare reload", `window.__beforeReload=true;return true;`); err != nil {
			return err
		}
		// Dispatch the reload before probing. A query sent to the retiring document
		// can hold WebView2's evaluation callback until the deadline.
		started := time.Now()
		deadline := started.Add(3 * time.Second)
		stopObserving := observeReload(w.Page(), started)
		ctx, cancel := context.WithDeadline(context.Background(), deadline)
		_, err := desktop.perform(ctx, func() (DesktopReply, error) {
			desktop.recoverWindow(w, false)
			return DesktopReply{}, nil
		})
		cancel()
		if err != nil {
			stopObserving()
			return fmt.Errorf("professional reload dispatch: %w", err)
		}
		phase := "waiting for first paint"
		err = nativeBy(deadline, func(ctx context.Context) bool {
			if !mainPainted(ctx, w) {
				return false
			}
			phase = "checking new document"
			ok, e := nativeEvalContext(ctx, w, `return !window.__beforeReload && !!document.querySelector(".advanced-shell .version-chip") && window.__youyuSmokeErrors.length===0;`)
			return e == nil && ok == true
		})
		stopObserving()
		if err != nil || w.ContentBounds() != before {
			return fmt.Errorf("professional reload failed: %v, %s, %+v -> %+v, document (ms) %s", err, phase, before, w.ContentBounds(), reopenDiagnostic(w, started))
		}
		fmt.Printf("Professional reload retained %+v after %v\n", before, time.Since(started))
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
	const alignedHeader = `
const header=document.querySelector(".main-surface .workspace-header");
if(!header) return false;
const box=header.getBoundingClientRect();
const origin=box.top-document.querySelector(".main-surface").getBoundingClientRect().top;
window.__headerOrigin ??= origin;
if(Math.abs(window.__headerOrigin-origin)>1)return false;
const actions=header.querySelector('.header-actions, [role=tablist]');
if(!actions || !actions.offsetHeight)return true;
const r=actions.getBoundingClientRect();
return r.top>=0 && r.bottom<=innerHeight && r.left>=0 && r.right<=innerWidth+1 &&
  [...actions.querySelectorAll('button')].every(b=>!b.offsetHeight || b.scrollHeight<=b.clientHeight+1);`
	if err := check("home header", alignedHeader); err != nil {
		return err
	}
	if err := check("version label fits sidebar", `
const chip=document.querySelector(".version-chip");
if(!chip?.textContent.trim())return false;
const range=document.createRange();
range.selectNodeContents(chip);
const text=range.getBoundingClientRect(), box=chip.getBoundingClientRect();
return text.width>0 && text.left>=box.left-1 && text.right<=box.right+1 && chip.scrollWidth<=chip.clientWidth+1;`); err != nil {
		return err
	}
	if err := check("no retired cloud entry", `const b=document.querySelector(".version-chip");if(!b)return false;for(let i=0;i<7;i++)b.click();return !document.querySelector(".settings-cloud-tab") && !document.querySelector(".registration-form");`); err != nil {
		return err
	}
	if err := check("reject retired cloud RPC", `try{await window.mygo.call("Business.Invoke","setCloudEnabled",[true],0);return false}catch{return true}`); err != nil {
		return err
	}
	if err := check("reject unknown desktop op", `try{await window.mygo.call("Desktop.Invoke","publishNotice",{});return false}catch{return true}`); err != nil {
		return err
	}
	for _, label := range []string{"节点", "连接", "流量", "测试", "桌宠", "设置"} {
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
		if err := until(alignedHeader); err != nil {
			return fmt.Errorf("%s header alignment or clipped controls: %w", label, err)
		}
		if label == "节点" || label == "测试" {
			if err := until(`
await document.fonts.ready;
const offsets=[];
for(const b of document.querySelectorAll('.main-surface .header-actions button')){
  if(!b.offsetHeight || !/[一-鿿]/.test(b.textContent) || b.childElementCount)continue;
  const box=b.getBoundingClientRect(), range=document.createRange();
  range.selectNodeContents(b);
  const text=range.getBoundingClientRect();
  if(text.height<=0 || text.top<box.top-1 || text.bottom>box.bottom+1)return false;
  offsets.push((text.top+text.bottom-box.top-box.bottom)/2);
}
return offsets.length>=2 && Math.max(...offsets)-Math.min(...offsets)<=1;`); err != nil {
				return fmt.Errorf("%s text baselines differ between adjacent actions: %w", label, err)
			}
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
if(tabs.length!==4) return false;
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
