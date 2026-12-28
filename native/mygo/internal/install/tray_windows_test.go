package install

import (
	"context"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/winapi"
	"golang.org/x/sys/windows"
)

type trayWindows struct {
	pid          uint32
	owner, popup windows.HWND
}

var findTrayWindow = windows.NewCallback(func(hwnd windows.HWND, w *trayWindows) uintptr {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err == nil && pid == w.pid {
		var name [64]uint16
		uiUser32.NewProc("GetClassNameW").Call(uintptr(hwnd), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		switch windows.UTF16ToString(name[:]) {
		case "MyGoApp":
			w.owner = hwnd
		case "#32768":
			if windows.IsWindowVisible(hwnd) {
				w.popup = hwnd
			}
		}
	}
	return 1
})

// Open the real native menu at first visibility, before a second UI dispatch
// can steal its focus. Never direct keyboard input at the foreground process.
func TestWindowsStartupTray(t *testing.T) {
	source := os.Getenv("YOUYU_TEST_APP_DIR")
	if source == "" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("YOUYU_CI_STANDARD_USER") != "1" {
		t.Skip("isolated Windows distribution job only")
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("expected restricted desktop token")
	}
	root, err := os.MkdirTemp("", "yt-")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "XDG_RUNTIME_DIR"} {
		t.Setenv(key, root)
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(root, "YouYu", "WebView2"))
	entry := filepath.Join(source, "YouYu.exe")
	cmd := exec.Command(entry)
	cmd.Dir = filepath.Dir(source)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	w := trayWindows{pid: uint32(cmd.Process.Pid)}
	defer func() {
		select {
		case <-done:
		default:
			if w.popup != 0 && windows.IsWindowVisible(w.popup) {
				procPostMessageW.Call(uintptr(w.popup), wmKeyDown, 0x1b, 0)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = exec.CommandContext(ctx, entry, QuitArgument).Run()
			select {
			case <-done:
			case <-time.After(12 * time.Second):
				t.Error("tray host still running")
				return
			}
		}
		if err := CheckWebViewIdle(); err != nil {
			t.Error("kept busy tray profile", err)
			return
		}
		if err := removeAllWithRetry(root); err != nil {
			t.Error(err)
		}
	}()
	await := func(timeout time.Duration, what string, ready func() bool) {
		t.Helper()
		for until := time.Now().Add(timeout); ; {
			if err := winapi.EnumWindows(findTrayWindow, &w); err != nil {
				t.Fatal(err)
			}
			if ready() {
				return
			}
			if time.Now().After(until) {
				thread, _ := windows.GetWindowThreadProcessId(w.owner, nil)
				var state windows.GUIThreadInfo
				state.Size = uint32(unsafe.Sizeof(state))
				if thread != 0 && windows.GetGUIThreadInfo(thread, &state) == nil {
					t.Logf("tray thread: active owner=%t, menu owner=%t, flags=%#x", state.Active == w.owner, state.MenuOwner == w.owner, state.Flags)
				}
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	main := closeTarget{pid: w.pid}
	await(launchTimeout, "first visible window", func() bool {
		if err := winapi.EnumWindows(findTestWindow, &main); err != nil {
			t.Fatal(err)
		}
		return w.owner != 0 && main.window != 0
	})
	// Pinned MyGo's Shell_NotifyIcon callback and the application's stable tray ID.
	hash := fnv.New32a()
	hash.Write([]byte("youyu"))
	if ok, _, e := procPostMessageW.Call(uintptr(w.owner), 0x8003, uintptr(hash.Sum32()|1<<31), 0x205); ok == 0 {
		t.Fatal(e)
	}
	await(2*time.Second, "tray popup", func() bool { return w.popup != 0 })
	popup := w.popup
	time.Sleep(200 * time.Millisecond)
	if !windows.IsWindowVisible(popup) {
		t.Fatal("startup dismissed the menu without input")
	}
	var menu uintptr
	if ok, _, e := uiUser32.NewProc("SendMessageTimeoutW").Call(uintptr(popup), 0x1e1, 0, 0, 2, 1000, uintptr(unsafe.Pointer(&menu))); ok == 0 || menu == 0 {
		t.Fatal("missing native menu", e)
	}
	count, _, _ := uiUser32.NewProc("GetMenuItemCount").Call(menu)
	if int32(count) <= 0 {
		t.Fatal("empty menu")
	}
	var text [128]uint16
	const byPosition = 0x400
	uiUser32.NewProc("GetMenuStringW").Call(menu, count-1, uintptr(unsafe.Pointer(&text[0])), 128, byPosition)
	if windows.UTF16ToString(text[:]) != "退出 YouYu" {
		t.Fatal("refusing unknown menu action")
	}
	send := func(key uintptr) {
		t.Helper()
		if ok, _, e := procPostMessageW.Call(uintptr(popup), wmKeyDown, key, 0); ok == 0 {
			t.Fatal(e)
		}
	}
	// The Win32 menu loop navigates with arrows. The pointer can already
	// be over an item, so verify the selection before sending Return.
	selected := func() int {
		t.Helper()
		if w.popup != popup || !windows.IsWindowVisible(popup) {
			t.Fatal("startup dismissed the menu during navigation")
		}
		for i := uintptr(0); i < count; i++ {
			state, _, _ := uiUser32.NewProc("GetMenuState").Call(menu, i, byPosition)
			if uint32(state) == 0xffffffff {
				t.Fatal("lost menu handle")
			}
			if state&0x80 != 0 {
				return int(i)
			}
		}
		return -1
	}
	last := -2
	await(time.Second, "highlighted Quit", func() bool {
		index := selected()
		if index == int(count)-1 {
			return true
		}
		if index != last {
			last = index
			if index < 0 {
				send(0x26)
			} else {
				send(0x28)
			}
		}
		return false
	})
	start := time.Now()
	send(vkReturn)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		t.Log("startup tray remained open, Quit to host exit", time.Since(start))
	case <-time.After(5 * time.Second):
		t.Fatal("tray quit exceeded five seconds")
	}
}
