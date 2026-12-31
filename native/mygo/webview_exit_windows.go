package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"golang.org/x/sys/windows"
)

// Keep the single-instance lock while the browser finishes its writes.
// Leave headroom within the updater's 15 s parent wait. The 5 s acceptance
// deadline is measured separately and never authorizes profile reuse.
const webViewShutdownBudget = 10 * time.Second

var webViewSession *install.WebViewSession

// Accessed only by the MyGo UI thread.
var browserShutdown struct {
	start time.Time
	ready bool
}

var (
	exitKernel32          = windows.NewLazySystemDLL("kernel32.dll")
	exitUser32            = windows.NewLazySystemDLL("user32.dll")
	exitOle32             = windows.NewLazySystemDLL("ole32.dll")
	procExitCurThreadID   = exitKernel32.NewProc("GetCurrentThreadId")
	procExitEnumThreadWnd = exitUser32.NewProc("EnumThreadWindows")
	procExitGetClassNameW = exitUser32.NewProc("GetClassNameW")
	procExitSetWndLongPtr = exitUser32.NewProc("SetWindowLongPtrW")
	procExitDefWndProcW   = exitUser32.NewProc("DefWindowProcW")
	procExitDestroyWindow = exitUser32.NewProc("DestroyWindow")
	procExitCoUninit      = exitOle32.NewProc("CoUninitialize")

	exitCleanupMu      sync.Mutex
	exitCleanupTargets []exitCleanupWindow
	exitCleanupEnumCB  = windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var buf [128]uint16
		n, _, _ := procExitGetClassNameW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 {
			cls := windows.UTF16ToString(buf[:n])
			if isOwnedExitCleanupClass(cls) {
				exitCleanupTargets = append(exitCleanupTargets, exitCleanupWindow{hwnd: hwnd, className: cls})
			}
		}
		return 1
	})
)

type exitCleanupWindow struct {
	hwnd      windows.HWND
	className string
}

func isOwnedExitCleanupClass(className string) bool {
	return strings.HasPrefix(className, "MyGo") || strings.HasPrefix(className, "YouYu.")
}

// MyGo's Windows backend leaves its hidden MyGoApp HWND (with a Go WndProc
// callback) alive and COM initialized when App.Run returns. During ExitProcess,
// MSCTF/IME DLL_PROCESS_DETACH can dispatch a window message into that Go
// callback after runtime.exit already holds exitLock, permanently deadlocking
// the process as a 1-thread zombie holding YouYu.exe open.
func cleanupOwnedThreadWindows() (destroyed int, foundApp bool) {
	tid, _, _ := procExitCurThreadID.Call()
	if tid == 0 {
		return 0, false
	}
	exitCleanupMu.Lock()
	exitCleanupTargets = exitCleanupTargets[:0]
	_, _, _ = procExitEnumThreadWnd.Call(tid, exitCleanupEnumCB, 0)
	targets := append([]exitCleanupWindow(nil), exitCleanupTargets...)
	exitCleanupTargets = exitCleanupTargets[:0]
	exitCleanupMu.Unlock()

	if procExitDefWndProcW.Find() != nil {
		return 0, false
	}
	defProc := procExitDefWndProcW.Addr()
	const gwlWndProc = ^uintptr(3) // GWLP_WNDPROC (-4)
	for _, t := range targets {
		if t.className == "MyGoApp" {
			foundApp = true
		}
		_, _, _ = procExitSetWndLongPtr.Call(uintptr(t.hwnd), gwlWndProc, defProc)
		if ok, _, _ := procExitDestroyWindow.Call(uintptr(t.hwnd)); ok != 0 {
			destroyed++
		}
	}
	return destroyed, foundApp
}

func cleanupNativeWindowsBeforeExit() {
	_, foundApp := cleanupOwnedThreadWindows()
	if foundApp && procExitCoUninit.Find() == nil {
		_, _, _ = procExitCoUninit.Call()
	}
}

func leaveInstalledWorkingDir() {
	install.LeaveInstallDir()
}

func prepareWebViewSession() error {
	s, err := install.BeginWebViewSession(verifyWindow && !liveNetworkCheck)
	if err != nil {
		if !verifyWindow && !acceptingInstallation && install.WebViewHostsReleased() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if restoreErr := biz.RecoverWindowsProxy(ctx); restoreErr != nil {
				err = errors.New("窗口无法启动，系统代理尚未恢复。请关闭其他实例后重试。")
			}
			cancel()
		}
		if !acceptingInstallation && !verifyWindow && !backgroundRequest(os.Args[1:]) && !mygo.App.WasOpenedAtLogin() {
			showStartupError(startupMessage(err))
		}
		return err
	}
	webViewSession = s
	if !verifyWindow {
		// MyGo creates this directory when it starts the first controller.
		// Check before that happens, without reading browser preferences.
		_, err := os.Stat(filepath.Join(os.Getenv("LOCALAPPDATA"), "YouYu", "WebView2"))
		desktop.freshWebViewProfile = os.IsNotExist(err)
	}
	return nil
}

func init() {
	// MyGo invokes OnQuit handlers in registration order, before relaunch.
	// Keep the instance lock until the profile is safe to hand off.
	mygo.App.OnQuit(func() {
		if webViewSession == nil {
			return
		}
		browserShutdown.ready = true
		start := browserShutdown.start
		if start.IsZero() {
			start = time.Now()
			// WM_ENDSESSION goes straight to OnQuit. Windows may terminate
			// us on return, before App.Run's deferred service close.
			closed := make(chan error, 1)
			go func() { closed <- service.closeEngine((*biz.Service).CloseForEndSession) }()
			select {
			case err := <-closed:
				if err != nil {
					log.Printf("Windows session cleanup: %v", err)
				}
			case <-time.After(2 * time.Second):
				log.Print("Windows session cleanup still pending")
			}
		}
		err := webViewSession.Finish(start.Add(webViewShutdownBudget))
		if err != nil {
			var fileErr *os.PathError
			if errors.As(err, &fileErr) {
				log.Printf("WebView2 shutdown elapsed=%s busy=%t op=%s err=%v", time.Since(start), errors.Is(err, install.ErrWebViewBusy), fileErr.Op, fileErr.Err)
			} else {
				log.Printf("WebView2 shutdown elapsed=%s err=%v", time.Since(start), err)
			}
		}
		if verifyWindow {
			if closed := desktop.mainCloseAt.Load(); closed != nil {
				start = *closed
			}
			if err != nil || time.Since(start) > 5*time.Second {
				failed.Store(true)
			}
		}
	})
}

var browserExits atomic.Uint64

func watchBrowserShutdown() {
	observer, ok := any(mygo.App).(interface{ WatchBrowserExit(func(uint32)) func() })
	var off func()
	if ok {
		off = observer.WatchBrowserExit(func(pid uint32) {
			browserExits.Add(1)
			webViewSession.BrowserExited(pid)
		})
	}
	mygo.App.OnWillQuit(func(e *mygo.QuitEvent) {
		if browserShutdown.ready {
			return
		}
		if !browserShutdown.start.IsZero() {
			e.PreventDefault()
			return
		}
		if off != nil {
			off()
		}
		browserShutdown.start = time.Now()
		drained := webViewSession.Drain(browserShutdown.start.Add(webViewShutdownBudget))
		select {
		case <-drained:
			browserShutdown.ready = true
		default:
			e.PreventDefault()
			go resumeAfterBrowserExit(drained)
		}
	})
}

func resumeAfterBrowserExit(drained <-chan struct{}) {
	<-drained
	mygo.RunOnMain(func() {
		// A direct WM_QUIT may have reached OnQuit during the wait.
		if browserShutdown.ready {
			return
		}
		browserShutdown.ready = true
		// MyGo clears its relaunch flag when WillQuit is deferred.
		if core.relaunch.Load() {
			mygo.App.Relaunch()
		} else {
			mygo.App.Quit()
		}
	})
}

func captureBrowserShutdown() {
	if webViewSession != nil {
		if err := webViewSession.CaptureBrowsers(); err != nil {
			log.Printf("WebView2 capture: %v", err)
		}
	}
}
