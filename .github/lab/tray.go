package install

import (
	"context"
	"fmt"
	"golang.org/x/sys/windows"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

type ownWindows struct {
	pid       uint32
	app, menu windows.HWND
}

var knownWindow = windows.NewCallback(func(h windows.HWND, v *ownWindows) uintptr {
	var owner uint32
	if _, e := windows.GetWindowThreadProcessId(h, &owner); e == nil && owner == v.pid {
		var name [100]uint16
		uiUser32.NewProc("GetClassNameW").Call(uintptr(h), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		switch windows.UTF16ToString(name[:]) {
		case "MyGoApp":
			v.app = h
		case "#32768":
			if windows.IsWindowVisible(h) {
				v.menu = h
			}
		}
	}
	return 1
})

func menuQuit(t *testing.T, pid uint32, main windows.HWND, observe bool) {
	t.Helper()
	var w = ownWindows{pid: pid}
	if e := windows.EnumWindows(knownWindow, unsafe.Pointer(&w)); e != nil || w.app == 0 || w.menu != 0 {
		t.Fatal("application menu host", w, e)
	}
	start := time.Now()
	foreground := uiUser32.NewProc("GetForegroundWindow")
	which := func() string {
		hwnd, _, _ := foreground.Call()
		switch windows.HWND(hwnd) {
		case 0:
			return "nil"
		case main:
			return "main"
		case w.app:
			return "app"
		case w.menu:
			return "menu"
		}
		var owner uint32
		windows.GetWindowThreadProcessId(windows.HWND(hwnd), &owner)
		if owner == pid {
			return "other-app-window"
		}
		return "external"
	}
	note := func(label string) {
		t.Logf("FOCUS %s after=%dms foreground=%s menuVisible=%v mainVisible=%v", label, time.Since(start).Milliseconds(), which(), windows.IsWindowVisible(w.menu), windows.IsWindowVisible(main))
	}
	note("pre")
	hash := fnv.New32a()
	hash.Write([]byte("youyu"))
	// The application's registered Shell_NotifyIcon callback, not a system-wide input event.
	if ok, _, e := procPostMessageW.Call(uintptr(w.app), 0x8003, uintptr(hash.Sum32()|1<<31), 0x205); ok == 0 {
		t.Fatal(e)
	}
	for limit := time.Now().Add(2 * time.Second); time.Now().Before(limit) && w.menu == 0; {
		time.Sleep(10 * time.Millisecond)
		if e := windows.EnumWindows(knownWindow, unsafe.Pointer(&w)); e != nil {
			t.Fatal(e)
		}
	}
	if w.menu == 0 {
		t.Fatal("tray menu missing")
	}
	send := uiUser32.NewProc("SendMessageTimeoutW")
	var m uintptr
	if ok, _, e := send.Call(uintptr(w.menu), 0x1e1, 0, 0, 2, 1000, uintptr(unsafe.Pointer(&m))); ok == 0 || m == 0 {
		t.Fatal("get menu", e)
	}
	n, _, _ := uiUser32.NewProc("GetMenuItemCount").Call(m)
	if n < 3 || n > 80 {
		t.Fatal("count", n)
	}
	var label [128]uint16
	uiUser32.NewProc("GetMenuStringW").Call(m, n-1, uintptr(unsafe.Pointer(&label[0])), 128, 0x400)
	if s := windows.UTF16ToString(label[:]); s != "退出 YouYu" {
		t.Fatal("unexpected command", s)
	}
	t.Logf("MENU verified %d/%d 退出 YouYu", n, n)
	note("presented")
	if observe {
		last := which()
		for end := time.Now().Add(200 * time.Millisecond); time.Now().Before(end); {
			time.Sleep(5 * time.Millisecond)
			if which() != last {
				note("changed")
				last = which()
			}
			if !windows.IsWindowVisible(w.menu) {
				note("dismissed-before-input")
				t.Fatal("popup closed without input")
			}
		}
		note("before-key")
	}
	sendKey := func(key uintptr) {
		if ok, _, e := procPostMessageW.Call(uintptr(w.menu), 0x100, key, 0); ok == 0 {
			t.Fatal(e)
		}
	}
	selected := func() int {
		for i := uintptr(0); i < n; i++ {
			state, _, _ := uiUser32.NewProc("GetMenuState").Call(m, i, 0x400)
			if uint32(state) == 0xffffffff {
				note("menu-unavailable")
				t.Fatal("menu unavailable")
			}
			if state&0x80 != 0 {
				return int(i)
			}
		}
		return -1
	}
	for steps := 0; steps <= int(n); steps++ {
		prev := selected()
		if prev == int(n)-1 {
			t.Log("MENU highlighted 退出 YouYu")
			sendKey(0x0d)
			return
		}
		if prev == -1 {
			sendKey(0x26)
		} else {
			sendKey(0x28)
		}
		for end := time.Now().Add(time.Second); selected() == prev; {
			if time.Now().After(end) {
				t.Fatal("no keyboard movement from", prev)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatal("quit item not highlighted")

}

func TestOrdinaryWindowsExit(t *testing.T) {
	checkLab(t)
	entry := filepath.Join(os.Getenv("YOUYU_TEST_APP_DIR"), "YouYu.exe")
	for _, mode := range []string{"tray", "tray-observe", "tray-ready", "hidden-tray", "close-quit", "setup"} {
		t.Run(mode, func(t *testing.T) {
			for i := 0; i < 6; i++ {
				if !t.Run(fmt.Sprint(i), func(t *testing.T) {
					root, err := os.MkdirTemp(os.Getenv("RUNNER_TEMP"), "usr-")
					if err != nil {
						t.Fatal(err)
					}
					for _, key := range []string{"APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "XDG_RUNTIME_DIR"} {
						t.Setenv(key, root)
					}
					// Default WebView2 path. No shared folder, install handshake, second activation or timeout probe.
					if os.Getenv("WEBVIEW2_USER_DATA_FOLDER") != "" {
						t.Fatal("unexpected profile override")
					}
					if mode == "close-quit" {
						dir := filepath.Join(root, "YouYu", "v2")
						if err = os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						if err = os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"settingsVersion":7,"closeBehavior":"quit"}`), 0600); err != nil {
							t.Fatal(err)
						}
					}
					ctx, cancel := context.WithTimeout(t.Context(), 55*time.Second)
					defer cancel()
					cmd := exec.Command(entry)
					cmd.Dir = filepath.Dir(filepath.Dir(entry))
					cmd.Stderr = os.Stderr
					started := time.Now()
					if err := cmd.Start(); err != nil {
						t.Fatal(err)
					}
					pid := uint32(cmd.Process.Pid)
					done := make(chan error, 1)
					go func() { done <- cmd.Wait() }()
					ended := false
					defer func() {
						if !ended {
							host := ownWindows{pid: pid}
							windows.EnumWindows(knownWindow, unsafe.Pointer(&host))
							if host.menu != 0 {
								procPostMessageW.Call(uintptr(host.menu), 0x100, 0x1b, 0)
							}
							exec.CommandContext(ctx, entry, QuitArgument).Run()
							select {
							case <-done:
							case <-ctx.Done():
								return
							}
						}
						if e := CheckWebViewIdle(); e != nil {
							t.Error(e)
							return
						}
						if e := removeAllWithRetry(root); e != nil {
							t.Error(e)
						}
					}()
					h, e := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
					if e != nil {
						t.Fatal(e)
					}
					defer windows.CloseHandle(h)
					target := closeTarget{pid: pid}
					for target.window == 0 && time.Since(started) < 25*time.Second {
						windows.EnumWindows(findTestWindow, unsafe.Pointer(&target))
						time.Sleep(10 * time.Millisecond)
					}
					if target.window == 0 {
						t.Fatal("no visible main window")
					}
					b := childOf(t, pid, "msedgewebview2.exe")
					if b == 0 {
						t.Fatal("missing WebView2")
					}
					defer windows.CloseHandle(b)
					t.Log("VISIBLE", mode, i, time.Since(started))
					if mode == "tray-ready" {
						time.Sleep(time.Second)
					}
					closed := time.Now()
					if mode == "close-quit" || mode == "hidden-tray" {
						if ok, _, e := procPostMessageW.Call(uintptr(target.window), 0x10, 0, 0); ok == 0 {
							t.Fatal(e)
						}
					}
					if mode == "hidden-tray" {
						for windows.IsWindowVisible(target.window) && time.Since(closed) < time.Second {
							time.Sleep(10 * time.Millisecond)
						}
						if windows.IsWindowVisible(target.window) {
							t.Fatal("not hidden")
						}
						if s, _ := windows.WaitForSingleObject(h, 0); s != 258 {
							t.Fatal("expected tray owner")
						}
					}
					switch mode {
					case "tray", "hidden-tray", "tray-ready", "tray-observe":
						menuQuit(t, pid, target.window, mode == "tray-observe")
					case "setup":
						if err := exec.CommandContext(ctx, entry, QuitArgument).Run(); err != nil {
							t.Fatal(err)
						}
					}
					s, e := windows.WaitForMultipleObjects([]windows.Handle{h, b}, true, uint32(max(0, time.Until(closed.Add(5*time.Second)).Milliseconds())))
					if e != nil || s != 0 {
						lateExit(t, h, b, pid, closed)
						t.Error("ordinary exit deadline", e, s)
					}
					select {
					case err := <-done:
						ended = true
						if err != nil {
							t.Fatal(err)
						}
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
					var c, x, k, u windows.Filetime
					exit := func(handle windows.Handle) int64 {
						var code uint32
						if e := windows.GetExitCodeProcess(handle, &code); e != nil || code != 0 {
							t.Fatal("exit code", code, e)
						}
						if e := windows.GetProcessTimes(handle, &c, &x, &k, &u); e != nil {
							t.Fatal(e)
						}
						return time.Unix(0, x.Nanoseconds()).Sub(closed).Milliseconds()
					}
					hostTime, webTime := exit(h), exit(b)
					t.Logf("ORDINARY mode=%s GUI=%dms browser=%dms", mode, hostTime, webTime)
					if webTime > hostTime {
						t.Error("browser outlived host")
					}
					owners, err := webViewOwners()
					if err != nil {
						t.Fatal(err)
					}
					markers, err := os.ReadDir(owners)
					if err != nil || len(markers) > 0 {
						t.Error("session residue before sweep", markers, err)
					}
				}) {
					break
				}
			}
		})
	}
}
