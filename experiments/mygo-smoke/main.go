// Development probe only: product operations continue to use the unchanged mock API.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/experiments/mygo-smoke/internal/biz"
	"github.com/fishknowsss/YouYu/experiments/mygo-smoke/kernel"
)

//go:embed page-check.js
var pageCheck string

type Smoke struct{}

func (Smoke) Ping() string { return "pong" }

type size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}
type display struct {
	Size         size `json:"size"`
	WorkAreaSize size `json:"workAreaSize"`
}
type metrics struct {
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	MinWidth   int     `json:"minWidth"`
	MinHeight  int     `json:"minHeight"`
	ZoomFactor float64 `json:"zoomFactor"`
}

var failed atomic.Bool
var checking bool
var interacting bool
var coreChecking bool
var focusedChecking bool
var coreEnabled bool
var desktop = &Desktop{}

func configureRuntimeMemory() {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(48 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
}

var verifyWindowStdio bool

func main() {
	configureRuntimeMemory()
	flag.BoolVar(&checking, "check", false, "run native window acceptance and exit")
	flag.BoolVar(&coreChecking, "core-check", false, "check the isolated real Mihomo child and exit")
	flag.BoolVar(&focusedChecking, "check-focused", false, "check only changed native window integration")
	flag.BoolVar(&coreEnabled, "core", os.Getenv("YOUYU_SMOKE_CORE") == "1", "enable the separate real-core development service")
	flag.BoolVar(&interacting, "interaction", os.Getenv("YOUYU_SMOKE_INTERACTION") == "1", "open an isolated real mouse acceptance fixture")
	flag.BoolVar(&verifyWindow, "verify-window", false, "check the packaged window in an isolated profile")
	flag.BoolVar(&liveNetworkCheck, "verify-live-network", false, "run the opt-in system proxy and TUN acceptance session")
	flag.BoolVar(&verifyWindowStdio, "business-stdio", false, "run the pure Go business engine over stdio JSON-RPC for isolated product checks")
	flag.Parse()
	if verifyWindowStdio {
		args := flag.Args()
		if len(args) < 3 {
			log.Fatal("usage: -business-stdio <resourcesDir> <dataDir> <version> [endpoint]")
		}
		endpoint := ""
		if len(args) > 3 {
			endpoint = args[3]
		}
		if err := biz.ServeStdio(biz.Options{
			ResourcesDir: args[0],
			DataDir:      args[1],
			AppVersion:   args[2],
			Endpoint:     endpoint,
		}, os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if liveNetworkCheck {
		verifyWindow = true
	}
	if focusedChecking || checking {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
	if productVersion != "" {
		mygo.App.SetName("YouYu")
		if liveNetworkCheck && !mygo.App.RequestSingleInstanceLock() {
			log.Fatal("请先退出运行中的 YouYu")
		}
		if verifyWindow {
			mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
		} else if !mygo.App.RequestSingleInstanceLock() {
			return
		}
		if err := initProduct(); err != nil {
			log.Fatal(err)
		}
		if verifyWindow && recoveryFixture != "1" {
			defer clearCheckProfile()
		}
		defer service.close()
		coreEnabled, coreChecking, checking, focusedChecking, interacting = false, false, false, false, false
	}
	if coreChecking {
		if err := checkCore(); err != nil {
			log.Printf("core acceptance failed: %v", err)
			os.Exit(1)
		}
		return
	}
	if coreEnabled {
		dir, err := filepath.Abs(".cache/core-user")
		if err != nil {
			log.Fatal(err)
		}
		options, err := developmentCoreOptions(dir)
		if err != nil {
			log.Fatal(err)
		}
		core.runtime, err = kernel.New(options)
		if err != nil {
			log.Fatal(err)
		}
		defer func() {
			if err := core.runtime.Close(); err != nil {
				log.Printf("core cleanup: %v", err)
			}
		}()
	}
	if productVersion == "" {
		mygo.Bind(Smoke{})
		mygo.Bind(core)
		mygo.App.SetName("YouYu Smoke")
	} else {
		mygo.Bind(service)
	}
	mygo.Bind(desktop)
	if interacting {
		mygo.Bind(interactionProbe)
	}
	if checking || productVersion != "" {
		mygo.App.OnWindowAllClosed(func() {})
	}
	mygo.App.WhenReady(func() {
		go func() {
			if focusedChecking {
				if err := checkFocused(); err != nil {
					fail(err)
				} else {
					mygo.App.Quit()
				}
				return
			}
			if checking {
				runChecks()
				return
			}
			m, err := nativeMetrics()
			if err != nil {
				fail(err)
				return
			}
			if err := initDesktop(desktop, m); err != nil {
				fail(err)
				return
			}
			if err := desktop.load(); err != nil {
				fail(err)
				return
			}
			if liveNetworkCheck {
				checkLiveNetwork()
				return
			}
			if verifyWindow {
				verifyProductWindow()
				return
			}
			if interacting {
				// Wait for the real pet hit region before putting the fixture under it.
				if err := nativeUntil(func() bool {
					v, _ := desktop.perform(context.Background(), func() (DesktopReply, error) { return DesktopReply{State: fmt.Sprint(desktop.hit.Width)}, nil })
					return v.State != "0"
				}); err != nil {
					fail(err)
					return
				}
				if err := startInteraction(); err != nil {
					fail(err)
				}
			}
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	if failed.Load() {
		os.Exit(1)
	}
}

func fail(err error) {
	failed.Store(true)
	log.Printf("native check failed: %v", err)
	mygo.App.Quit()
}

// Pure Go implementation matching src/main/windowSizing.ts line-for-line
// (verified against metrics.mjs in TestWindowMetricsMatchesWindows).
func positiveRatio(value, baseline int) float64 {
	if value > 0 && baseline > 0 {
		return float64(value) / float64(baseline)
	}
	return 1
}

func calculate(d display) (metrics, error) {
	const (
		baseDispW, baseDispH = 1920, 1080
		baseWinW, baseWinH   = 900, 600
		minScale, maxScale   = 0.5, 2.0
	)
	displayScale := math.Min(positiveRatio(d.Size.Width, baseDispW), positiveRatio(d.Size.Height, baseDispH))
	availableScale := math.Min(positiveRatio(d.WorkAreaSize.Width, baseWinW), positiveRatio(d.WorkAreaSize.Height, baseWinH))
	boundedDisplayScale := math.Min(maxScale, math.Max(minScale, displayScale))
	targetScale := math.Min(boundedDisplayScale, availableScale)
	width := max(1, int(math.Round(baseWinW*targetScale)))
	height := max(1, int(math.Round(baseWinH*targetScale)))
	zoomFactor := math.Min(float64(width)/baseWinW, float64(height)/baseWinH)
	return metrics{
		Width:      width,
		Height:     height,
		MinWidth:   width,
		MinHeight:  height,
		ZoomFactor: zoomFactor,
	}, nil
}
func nativeMetrics() (metrics, error) {
	d := mygo.Screen.PrimaryDisplay()
	return calculate(display{size{d.Bounds.Width, d.Bounds.Height}, size{d.WorkArea.Width, d.WorkArea.Height}})
}

const errorProbe = `window.__youyuSmokeErrors=[];
addEventListener('error', e => window.__youyuSmokeErrors.push(e.message));
addEventListener('unhandledrejection', e => window.__youyuSmokeErrors.push(String(e.reason)));`

func newWindow(m metrics, macMain bool) *mygo.Window {
	zoom := m.ZoomFactor
	preload := errorProbe
	if checking && os.Getenv("YOUYU_SMOKE_BAD_ZOOM") == "1" {
		zoom = 1
	}
	background := "#f5f0fb"
	if macMain && runtime.GOOS == "darwin" {
		// Keep the native window and WebView underlay in the same appearance
		// as the CSS surface while AppKit resizes or WebKit repaints.
		background = "light-dark(#f5f0fb, #1e1a25)"
		preload += fmt.Sprintf("\nglobalThis.__youyuProfessionalScale = %g;", zoom)
		zoom = 1
	}
	options := mygo.WindowOptions{
		Title: "YouYu", Width: m.Width, Height: m.Height,
		Hidden:   true,
		MinWidth: m.MinWidth, MinHeight: m.MinHeight, UseContentSize: true,
		TitleBarStyle: mygo.TitleBarHidden, BackgroundColor: background,
		Page: mygo.PageOptions{ZoomFactor: zoom, PreloadScript: preload},
	}
	if macMain && runtime.GOOS == "darwin" {
		// Keep AppKit's real toolbar and standard circular buttons. Request
		// an inset for the group, without changing the native button sizes.
		options.TitleBarStyle = mygo.TitleBarHiddenInset
		options.TrafficLightPosition = &mygo.Point{X: 24, Y: 19}
	}
	w := mygo.NewWindow(options)
	if macMain {
		configureMainChrome(w)
	}
	w.OnReadyToShow(func() {
		if runtime.GOOS == "darwin" && desktop.isMainWindow(w) {
			return
		}
		if checking {
			w.ShowInactive()
		} else {
			w.Show()
		}
	})
	w.Page().OnDOMReady(func() {
		if runtime.GOOS == "darwin" && desktop.isMainWindow(w) {
			return
		}
		w.Page().SetZoomFactor(zoom)
	})
	return w
}
func loadAndCheck(w *mygo.Window, path, page string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	loaded := make(chan error, 1)
	finish := func(err error) {
		select {
		case loaded <- err:
		default:
		}
	}
	offReady := w.Page().OnDOMReady(func() { finish(nil) })
	offFail := w.Page().OnDidFailLoad(func(err *mygo.LoadError) { finish(fmt.Errorf("page load: %v", err)) })
	defer offReady()
	defer offFail()
	w.Page().LoadURL(path)
	select {
	case err := <-loaded:
		if err != nil {
			return nil, err
		}
	case <-ctx.Done():
		return nil, fmt.Errorf("%s load: %w", page, ctx.Err())
	}
	options, _ := json.Marshal(map[string]string{"page": page})
	// Eval probes expression syntax first; an async expression avoids a spurious
	// WKWebView SyntaxError event before its statement-body fallback.
	value, err := w.Page().EvalContext(ctx, "(async()=>{\n"+pageCheck+"\nreturn await globalThis.__youyuNativeCheck("+string(options)+");\n})()")
	if err != nil {
		_ = screenshot(w, "failure")
		details, _ := w.Page().Eval("JSON.stringify({step:window.__youyuCheckStep,visibility:document.visibilityState,errors:window.__youyuSmokeErrors,heading:document.querySelector('h1')?.textContent,width:innerWidth,height:innerHeight})")
		log.Printf("page diagnostic: %v", details)
		return nil, fmt.Errorf("%s: %w", page, err)
	}
	result, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: invalid check report", page)
	}
	return result, nil
}
func screenshot(w *mygo.Window, name string) error {
	png, err := w.CapturePage()
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(".cache", name+".png"), png, 0644)
}
func runChecks() {
	results := []map[string]any{}
	err := checkAll(&results)
	if err == nil {
		err = checkDesktop(&results)
	}
	report := map[string]any{"passed": err == nil, "checks": results, "business": "mock", "platform": runtime.GOOS, "arch": runtime.GOARCH}
	if err != nil {
		report["error"] = err.Error()
	}
	data, marshalErr := json.MarshalIndent(report, "", "  ")
	if marshalErr != nil {
		fail(marshalErr)
		return
	}
	if writeErr := os.WriteFile(".cache/result.json", append(data, '\n'), 0644); writeErr != nil {
		fail(writeErr)
		return
	}
	if err != nil {
		fail(err)
		return
	}
	fmt.Printf("Native acceptance passed: %d checks; report: .cache/result.json\n", len(results))
	mygo.App.Quit()
}
func checkAll(results *[]map[string]any) error {
	displays := []display{
		{size{1024, 576}, size{1024, 552}}, {size{1536, 864}, size{1536, 824}},
		{size{1920, 1080}, size{1920, 1040}}, {size{2048, 1152}, size{2048, 1112}},
		{size{2560, 1440}, size{2560, 1400}}, {size{1920, 1080}, size{1200, 500}},
	}
	for _, d := range displays {
		m, err := calculate(d)
		if err != nil {
			return err
		}
		w := newWindow(m, false)
		for _, phase := range []string{"first-load", "reload"} {
			result, err := loadAndCheck(w, "/?demo=readme", "easy")
			if err != nil {
				w.Close()
				return fmt.Errorf("%dx%d %s: %w", m.Width, m.Height, phase, err)
			}
			if math.Abs(w.Page().ZoomFactor()-m.ZoomFactor) > 0.001 {
				w.Close()
				return fmt.Errorf("%s: lost window zoom", phase)
			}
			result["window"] = fmt.Sprintf("%dx%d", m.Width, m.Height)
			result["phase"] = phase
			*results = append(*results, result)
		}
		if m.Width == 480 {
			if err := screenshot(w, "small-easy"); err != nil {
				return err
			}
		}
		w.Close()
	}
	m, err := calculate(display{size{1920, 1080}, size{1920, 1040}})
	if err != nil {
		return err
	}
	w := newWindow(m, false)
	defer w.Close()
	pages := []struct{ page, path string }{
		{"registration", "/"}, {"home", "/?demo=readme&mode=advanced"},
		{"nodes", "/?demo=readme&mode=advanced&page=nodes"},
		{"test", "/?demo=readme&mode=advanced&page=test"},
		{"settings", "/?demo=readme&mode=advanced&page=settings"},
		{"petPreview", "/?demo=readme&mode=advanced&page=petPreview"},
	}
	for _, p := range pages {
		result, err := loadAndCheck(w, p.path, p.page)
		if err != nil {
			return err
		}
		*results = append(*results, result)
		if err := screenshot(w, p.page); err != nil {
			return err
		}
	}
	scaledMetrics, err := calculate(display{size{1536, 864}, size{1536, 824}})
	if err != nil {
		return err
	}
	scaledMain := newWindow(scaledMetrics, false)
	defer scaledMain.Close()
	if _, err := loadAndCheck(scaledMain, "/?demo=readme", "easy"); err != nil {
		return err
	}
	for _, p := range []struct {
		page, path    string
		width, height int
	}{
		{"pet", "/?view=pet", 184, 194},
		{"notice", "/?demo=readme&view=notice&notice=warning", 336, 188},
	} {
		aux := mygo.NewWindow(mygo.WindowOptions{
			Title: "YouYu Smoke " + p.page, Width: p.width, Height: p.height,
			Hidden: true, UseContentSize: true, Frameless: true, Transparent: true,
			Page: mygo.PageOptions{PreloadScript: errorProbe},
		})
		aux.ShowInactive()
		result, err := loadAndCheck(aux, p.path, p.page)
		if err == nil && (math.Abs(aux.Page().ZoomFactor()-1) > 0.001 || math.Abs(scaledMain.Page().ZoomFactor()-scaledMetrics.ZoomFactor) > 0.001) {
			err = fmt.Errorf("auxiliary window changed page zoom")
		}
		if err == nil {
			_, err = loadAndCheck(scaledMain, "/?demo=readme", "easy")
			if err == nil && math.Abs(aux.Page().ZoomFactor()-1) > 0.001 {
				err = fmt.Errorf("main reload changed auxiliary zoom")
			}
			if err == nil {
				result["scaledMainReload"] = true
			}
		}
		if err == nil {
			err = screenshot(aux, p.page)
		}
		aux.Close()
		if err != nil {
			return err
		}
		*results = append(*results, result)
	}
	native, err := nativeMetrics()
	if err != nil {
		return err
	}
	n := newWindow(native, false)
	defer n.Close()
	result, err := loadAndCheck(n, "/?demo=readme", "easy")
	if err != nil {
		return err
	}
	b, area := n.Bounds(), mygo.Screen.PrimaryDisplay().WorkArea
	if b.X < area.X || b.Y < area.Y || b.X+b.Width > area.X+area.Width || b.Y+b.Height > area.Y+area.Height {
		return fmt.Errorf("native window outside actual work area: %+v vs %+v", b, area)
	}
	result["phase"] = "native-work-area"
	*results = append(*results, result)
	return nil
}
