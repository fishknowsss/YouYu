//go:build youyucheck

package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

var checkNativeNetwork func()
var checkPetInput func() error

func init() {
	var stdio, interaction bool
	var soak time.Duration
	verification.parse = func() bool {
		flag.BoolVar(&verifyWindow, "verify-window", false, "verify a disposable product profile")
		if checkNativeNetwork != nil {
			flag.BoolVar(&liveNetworkCheck, "verify-live-network", false, "opt-in system proxy and TUN acceptance")
		}
		flag.BoolVar(&stdio, "business-stdio", false, "isolated native service verification")
		flag.BoolVar(&interaction, "interaction", false, "interactive input fixture")
		flag.DurationVar(&soak, "soak", 0, "run a hidden desktop session forwarding loopback traffic")
		flag.Parse()
		if soak != 0 {
			if soak < time.Minute || liveNetworkCheck || stdio || interaction {
				log.Fatal("soak needs at least one minute and its own isolated process")
			}
			verifyWindow = true
		}
		if stdio {
			args := flag.Args()
			if len(args) < 3 {
				log.Fatal("missing isolated profile arguments")
			}
			name := "mihomo"
			if runtime.GOOS == "windows" {
				name += ".exe"
			}
			binary, err := os.ReadFile(filepath.Join(args[0], name))
			if err != nil {
				log.Fatal(err)
			}
			if err = biz.ServeStdio(biz.Options{ResourcesDir: args[0], DataDir: args[1], AppVersion: args[2], MihomoSHA256: fmt.Sprintf("%x", sha256.Sum256(binary))}, os.Stdin, os.Stdout); err != nil {
				log.Fatal(err)
			}
			return true
		}
		verifyWindow = verifyWindow || liveNetworkCheck || interaction
		if interaction {
			mygo.Bind(interactionProbe)
			verification.interaction = func(op string) error {
				switch op {
				case "wave":
					interactionProbe.waves++
				case "startDrag":
					interactionProbe.drags++
				case "stopDrag":
					interactionProbe.drops++
				}
				return interactionProbe.record()
			}
		}
		if verifyWindow {
			verification.probe = errorProbe
		}
		return false
	}
	verification.run = func() {
		switch {
		case soak > 0:
			if err := checkConnectedIdle(soak); err != nil {
				fail(err)
				return
			}
			mygo.App.Quit()
		case liveNetworkCheck:
			checkNativeNetwork()
		case interaction:
			err := nativeUntil(func() bool {
				var ready bool
				_, _ = desktop.perform(context.Background(), func() (DesktopReply, error) {
					ready = desktop.petReady && desktop.hit.Width > 0
					return DesktopReply{}, nil
				})
				return ready
			})
			if err == nil {
				err = startInteraction()
			}
			if err == nil && checkPetInput != nil && os.Getenv("YOUYU_VERIFY_PET_INPUT") == "1" {
				err = checkPetInput()
				if err == nil {
					mygo.App.Quit()
				}
			}
			if err != nil {
				fail(err)
			}
		default:
			verifyProductWindow()
		}
	}
	verification.cleanup = clearCheckProfile
	verification.fixture = configureWindowFixture
	verification.platform = func(dir string) biz.PlatformAdapter { return isolatedDesktop{biz.NewDefaultPlatformAdapter(dir)} }
}

const errorProbe = `window.__youyuSmokeErrors=[];
addEventListener('error', e => window.__youyuSmokeErrors.push(e.message));
addEventListener('unhandledrejection', e => window.__youyuSmokeErrors.push(String(e.reason)));
// Record only elapsed times. Never include resource URLs or user data.
(() => {
  const now = () => Math.round(performance.now());
  const stages = {start:now(), dom:0, role:0, shell:0, image:0, frame:0, next:0, painted:0};
  addEventListener('DOMContentLoaded', () => { stages.dom=now(); }, {once:true});
  const role = new MutationObserver(() => {
    if (!document.documentElement?.dataset.platform) return;
    stages.role=now();
    role.disconnect();
  });
  role.observe(document, {subtree:true,attributes:true,attributeFilter:['data-platform']});
  const mounted = new MutationObserver(() => {
    const shell = document.querySelector('.app-shell');
    if (!shell) return;
    mounted.disconnect();
    stages.shell=now();
    const icon = document.querySelector('.easy-power-button .brand-mark, .mac-titlebar-brand .brand-mark');
    if (icon?.complete) stages.image=now();
    else icon?.addEventListener('load', () => { stages.image=now(); }, {once:true});
    requestAnimationFrame(() => {
      stages.frame=now();
      requestAnimationFrame(() => { stages.next=now(); });
    });
    const painted = new MutationObserver(() => { stages.painted=now(); painted.disconnect(); });
    painted.observe(shell,{attributes:true,attributeFilter:['data-youyu-painted']});
  });
  mounted.observe(document,{childList:true,subtree:true});
  window.__youyuStartup = opened => {
    const navigation = performance.getEntriesByType('navigation')[0];
    const origin = opened && performance.timeOrigin ? Math.round(performance.timeOrigin - opened) : undefined;
    return JSON.stringify({...stages,origin,response:Math.round(navigation?.responseEnd || 0),now:now(),hidden:document.hidden});
  };
})();`

func screenshot(w *mygo.Window, name string) error {
	png, err := w.CapturePage()
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(".cache", name+".png"), png, 0644)
}
func nativeEval(w *mygo.Window, body string) (any, error) {
	return nativeEvalContext(context.Background(), w, body)
}

func nativeEvalContext(parent context.Context, w *mygo.Window, body string) (any, error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	return w.Page().EvalContext(ctx, "(async()=>{\n"+body+"\n})()")
}
func nativeUntil(check func() bool) error {
	return nativeUntilFor(3*time.Second, check)
}
func nativeUntilFor(timeout time.Duration, check func() bool) error {
	return nativeBy(time.Now().Add(timeout), func(context.Context) bool { return check() })
}

func nativePageUntil(check func(context.Context) bool) error {
	return nativeBy(time.Now().Add(3*time.Second), check)
}

func nativeBy(deadline time.Time, check func(context.Context) bool) error {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		if !time.Now().Before(deadline) {
			return context.DeadlineExceeded
		}
		if check(ctx) {
			// A synchronous native call can finish after the deadline.
			if !time.Now().Before(deadline) {
				return context.DeadlineExceeded
			}
			return nil
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func clearCheckProfile() {
	if liveNetworkCheck {
		for _, name := range []string{"proxy-ownership.plist", "system-proxy-ownership.json"} {
			if _, err := os.Stat(filepath.Join(dataDir, name)); !os.IsNotExist(err) {
				fmt.Printf("LIVE retained recovery journal in %s\n", dataDir)
				return
			}
		}
	}
	if !strings.HasPrefix(filepath.Base(dataDir), "youyu-window-") {
		return
	}
	_ = os.RemoveAll(dataDir)
}

// Window fixtures may exercise a real core, never the host network settings.
// Explicit live-network acceptance uses the normal native adapter.
type isolatedDesktop struct{ biz.PlatformAdapter }

// Never read or create a real login keychain item in an isolated window.
func (isolatedDesktop) ReadSecretKey(string, bool) ([]byte, error) {
	return make([]byte, 32), nil
}

func (isolatedDesktop) EnableSystemProxy(context.Context, string, int) error { return nil }
func (isolatedDesktop) RestoreSystemProxy(context.Context, string) error     { return nil }
func (isolatedDesktop) WatchNetwork(ctx context.Context, _ string, _ func(string)) error {
	<-ctx.Done()
	return nil
}
