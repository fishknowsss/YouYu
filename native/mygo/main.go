// Both desktop targets use the same Go service and packaged React frontend.
package main

import (
	"context"
	"errors"
	"log"
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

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
var acceptingInstallation bool
var desktop = &Desktop{}

func configureRuntimeMemory() {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(48 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
}

// Test-only entry points are linked solely by the youyucheck build tag.
var verification struct {
	parse       func() bool
	run         func()
	cleanup     func()
	platform    func(string) biz.PlatformAdapter
	fixture     func() (func(), error)
	interaction func(string) error
	probe       string
	revealed    chan struct{}
}
var liveNetworkCheck bool

func main() {
	configureRuntimeMemory()
	leaveInstalledWorkingDir()
	if runPlatformHelper(os.Args[1:]) {
		return
	}
	if len(os.Args) == 2 && os.Args[1] == install.AcceptArgument && productVersion != "" && verification.parse == nil {
		acceptingInstallation = true
		os.Args = os.Args[:1]
	}
	if verification.parse != nil && verification.parse() {
		return
	}
	if productVersion == "" {
		log.Fatal("请从项目根目录启动 YouYu")
	}
	if verifyWindow && !liveNetworkCheck {
		mygo.App.SetName("YouYu Check")
	} else {
		mygo.App.SetName("YouYu")
	}
	configureProcessIdentity()
	quitOnly := len(os.Args) == 2 && os.Args[1] == install.QuitArgument && verification.parse == nil
	var instance *instanceServer
	if !verifyWindow || liveNetworkCheck {
		var err error
		instance, err = startInstance()
		if err != nil {
			if !quitOnly && !verifyWindow && !acceptingInstallation && !backgroundRequest(os.Args[1:]) && !mygo.App.WasOpenedAtLogin() {
				reportStartupError(err)
			}
			os.Exit(1)
		}
		if instance == nil {
			return
		}
	}
	if quitOnly {
		if instance != nil {
			instance.close()
		}
		return
	}
	if err := prepareWebViewSession(); err != nil {
		os.Exit(1)
	}
	if verifyWindow {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
	if err := initProduct(); err != nil {
		if acceptingInstallation {
			os.Exit(1)
		}
		if verifyWindow {
			log.Fatal(err)
		}
		reportStartupError(err)
		os.Exit(1)
	}
	if verifyWindow {
		defer verification.cleanup()
	}
	defer service.close(false)
	mygo.Bind(service)
	mygo.Bind(desktop)
	mygo.App.OnWindowAllClosed(func() {})
	runCtx, cancelRuntime := context.WithCancel(context.Background())
	defer cancelRuntime()
	mygo.App.WhenReady(func() {
		watchBrowserShutdown()
		go func() {
			err := initDesktop(desktop)
			if err == nil {
				_, err = desktop.perform(context.Background(), func() (DesktopReply, error) { return DesktopReply{}, desktop.load() })
			}
			if err != nil {
				fail(err)
				return
			}
			if instance != nil {
				close(instance.ready)
				if !verifyWindow {
					go install.SweepAfterLaunch(runCtx)
				}
			}
			if verifyWindow {
				verification.run()
			}
		}()
	})
	err := mygo.App.Run()
	cleanupNativeWindowsBeforeExit()
	if err != nil {
		log.Fatal(err)
	}
	if failed.Load() {
		if verifyWindow {
			verification.cleanup()
		}
		os.Exit(1)
	}
}

func reportStartupError(err error) {
	message := startupMessage(err)
	mygo.App.WhenReady(func() {
		go func() {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Title: "YouYu", Message: message, Buttons: []string{"关闭"}})
			mygo.App.Quit()
		}()
	})
	_ = mygo.App.Run()
	cleanupNativeWindowsBeforeExit()
}

func startupMessage(err error) string {
	const generic = "无法打开本机数据，请检查文件权限和剩余空间后重试。"
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return generic
	}
	msg := biz.RedactDiagnosticText(err.Error())
	if msg == "" || len([]rune(msg)) > 120 || strings.ContainsAny(msg, "\\/:\r\n") {
		return generic
	}
	return msg
}

func fail(err error) {
	failed.Store(true)
	log.Printf("native check failed: %v", err)
	mygo.App.Quit()
}

// Prefer 1:1 native clarity (900x600) whenever the work area fits it; only
// shrink proportionally on smaller displays/work areas so nothing clips.
func positiveRatio(value, baseline int) float64 {
	if value > 0 && baseline > 0 {
		return float64(value) / float64(baseline)
	}
	return 1
}

func calculate(d display) (metrics, error) {
	const baseWinW, baseWinH = 900, 600
	availableScale := math.Min(positiveRatio(d.WorkAreaSize.Width, baseWinW), positiveRatio(d.WorkAreaSize.Height, baseWinH))
	targetScale := math.Min(1, availableScale)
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
func nativeMetrics(d mygo.Display) (metrics, error) {
	m, err := calculate(display{size{d.Bounds.Width, d.Bounds.Height}, size{d.WorkArea.Width, d.WorkArea.Height}})
	if runtime.GOOS == "windows" {
		// Both modes must fit the same Snap zone. Keep 900x600 as the default,
		// but allow the professional surface to scale into narrower work areas.
		m.MinWidth, m.MinHeight = min(m.Width, 380), min(m.Height, 420)
	}
	return m, err
}

// MyGo installs its authenticated bridge before document-start scripts.
// Start only on the bundled main page. The normal role and snapshot calls
// still perform both caller checks and the renderer consumes each reply once.
const mainPreload = `
if (location.href === 'mygo://localhost/?native=1' && window.mygo) {
  const role = window.mygo.call('Desktop.Invoke', 'role', {});
  const snapshot = role.then(() => window.mygo.call('Business.Invoke', 'getSnapshot', [], 0));
  snapshot.catch(() => {});
  window.__youyuFirst = { role, snapshot };
}
`

func newMainWindow(m metrics) *mygo.Window {
	// Only the professional layout uses display scaling. Keep the WebView
	// at native zoom so switching modes never multiplies the two scales.
	options := mygo.WindowOptions{
		Title: "YouYu", Width: m.Width, Height: m.Height, Hidden: true,
		DisableFullScreen: true, DisableMaximize: true,
		MinWidth: m.MinWidth, MinHeight: m.MinHeight, UseContentSize: true,
		TitleBarStyle: mygo.TitleBarHidden, BackgroundColor: "light-dark(#f5f0fb, #1e1a25)",
		Page: mygo.PageOptions{ZoomFactor: 1, PreloadScript: verification.probe},
	}
	if runtime.GOOS == "darwin" {
		options.Page.PreloadScript += mainPreload
		options.TitleBarStyle = mygo.TitleBarHiddenInset
		options.TrafficLightPosition = &mygo.Point{X: 24, Y: 19}
	} else if runtime.GOOS == "windows" {
		options.TitleBarHeight = 52
	}
	w := mygo.NewWindow(options)
	configureMainChrome(w)
	return w
}
