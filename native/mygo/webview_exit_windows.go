package main

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

// Keep the single-instance lock while the browser finishes its writes.
// Leave headroom within the updater's 15 s parent wait. The 5 s acceptance
// deadline is measured separately and never authorizes profile reuse.
const webViewShutdownBudget = 10 * time.Second

var webViewSession *install.WebViewSession

func leaveInstalledWorkingDir() {
	install.LeaveInstallDir()
}

func prepareWebViewSession() error {
	s, err := install.BeginWebViewSession(verifyWindow && !liveNetworkCheck)
	if err != nil {
		if !acceptingInstallation && !verifyWindow && !backgroundRequest(os.Args[1:]) && !slices.Contains(os.Args[1:], "--mygo-opened-at-login") {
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
	// Register before RequestSingleInstanceLock releases its socket.
	mygo.App.OnQuit(func() {
		if webViewSession == nil {
			return
		}
		start := time.Now()
		err := webViewSession.Finish(start.Add(webViewShutdownBudget))
		if err != nil {
			log.Printf("WebView2 shutdown: %v", err)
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
