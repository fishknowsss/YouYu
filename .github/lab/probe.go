package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

func checkLab(t *testing.T) {
	t.Helper()
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("YOUYU_CI_STANDARD_USER") != "1" || windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("only disposable reduced token")
	}
}
func lateExit(t *testing.T, host, h windows.Handle, pid uint32, start time.Time) {
	for _, offset := range []time.Duration{5, 6, 8, 10, 12, 16} {
		d := offset * time.Second
		if tail := time.Until(start.Add(d)); tail > 0 {
			windows.WaitForMultipleObjects([]windows.Handle{host, h}, true, uint32(tail.Milliseconds()))
		}
		a, _ := windows.WaitForSingleObject(host, 0)
		b, _ := windows.WaitForSingleObject(h, 0)
		var c, e, k, u windows.Filetime
		times := func(p windows.Handle) string {
			if err := windows.GetProcessTimes(p, &c, &e, &k, &u); err != nil {
				return err.Error()
			}
			ms := int64(-1)
			if e != (windows.Filetime{}) {
				ms = time.Unix(0, e.Nanoseconds()).Sub(start).Milliseconds()
			}
			return fmt.Sprintf("exit=%dms cpu=%dms", ms, (k.LowDateTime+u.LowDateTime)/10000)
		}
		t.Logf("LATE at=%v GUI=%d %s browser=%d %s", time.Since(start), a, times(host), b, times(h))
		if a == 0 && b == 0 {
			return
		}
		snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
		if err != nil {
			continue
		}
		var proc windows.ProcessEntry32
		proc.Size = uint32(unsafe.Sizeof(proc))
		web, _ := windows.GetProcessId(h)
		for err = windows.Process32First(snap, &proc); err == nil; err = windows.Process32Next(snap, &proc) {
			if proc.ParentProcessID == pid || proc.ParentProcessID == web || proc.ProcessID == pid {
				t.Logf("LATE child=%s pid=%d parent=%d threads=%d", windows.UTF16ToString(proc.ExeFile[:]), proc.ProcessID, proc.ParentProcessID, proc.Threads)
			}
		}
		windows.CloseHandle(snap)
	}
}

func snapshotStage(t *testing.T, root, label string) string {
	names, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, entry := range names {
		parts = append(parts, entry.Name())
		if !strings.HasPrefix(entry.Name(), cleanupPrefix) {
			continue
		}
		stage := filepath.Join(root, entry.Name())
		children, e := os.ReadDir(stage)
		if e != nil {
			parts = append(parts, e.Error())
			continue
		}
		for _, file := range children {
			parts = append(parts, file.Name())
		}
		if strings.Contains(label, "limit") {
			t.Log("lockers", findLockingProcesses(stage))
		}
	}
	t.Log("STAGE", label, parts)
	return strings.Join(parts, ",")
}

func TestWindowsInstallLifecycleProbe(t *testing.T) {
	checkLab(t)
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 124; i++ {
		mode := "none"
		if i >= 120 {
			mode = []string{"helper", "dir", "share", "owner"}[i-120]
		}
		t.Run(fmt.Sprintf("%03d-%s", i, mode), func(t *testing.T) {
			w := tempLocation(t)
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			root := filepath.Dir(w.dir)
			must(os.MkdirAll(filepath.Join(w.dir, "resources"), 0700))
			must(os.WriteFile(w.exe(), data, 0700))
			hash := strings.Repeat("1", 64)
			meta := "{\"schema\":2,\"name\":\"YouYu\",\"version\":\"2.4.10\",\"target\":\"windows-x64\",\"coreSha256\":\"" + hash + "\",\"sourceSha256\":\"" + hash + "\"}"
			must(os.WriteFile(filepath.Join(w.dir, "resources", "YouYu.json"), []byte(meta), 0600))
			must(w.register("2.4.10"))
			t.Setenv("LOCALAPPDATA", t.TempDir())
			cmd := exec.Command(w.exe(), "-test.run=^TestRemoveFixture$")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "YOUYU_REMOVE_FIXTURE_KEY="+w.key)
			cmd.Stderr = os.Stderr
			must(cmd.Start())
			var held *os.File
			if mode != "none" {
				for until := time.Now().Add(2 * time.Second); time.Now().Before(until) && held == nil; {
					dirs, _ := filepath.Glob(filepath.Join(root, cleanupPrefix+"*"))
					if len(dirs) != 1 {
						time.Sleep(time.Millisecond)
						continue
					}
					dir := dirs[0]
					if mode == "dir" {
						if h, e := pinCleanupStage(dir); e == nil {
							held = os.NewFile(uintptr(h), dir)
						}
					} else {
						name := "cleanup.exe"
						share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
						if mode == "share" || mode == "owner" {
							share |= windows.FILE_SHARE_DELETE
						}
						if mode == "owner" {
							name = "YouYu.exe"
						}
						held, _ = openCleanupFile(filepath.Join(dir, name), windows.GENERIC_READ, share)
					}
					if held == nil {
						time.Sleep(time.Millisecond)
					}
				}
			}
			must(cmd.Wait())
			start := time.Now()
			if mode != "none" {
				if held == nil {
					t.Fatal("missed contention window")
				}
				time.Sleep(100 * time.Millisecond)
				snapshotStage(t, root, "before-release-"+mode)
				must(held.Close())
			}
			for {
				files, e := os.ReadDir(root)
				must(e)
				if len(files) == 0 {
					t.Logf("REMOVAL mode=%s clean=%v", mode, time.Since(start))
					break
				}
				if time.Since(start) > 5*time.Second {
					snapshotStage(t, root, "limit-"+mode)
					if mode == "none" {
						t.Error("unassisted removal left residue")
					}
					cleanStaleStagingDirs(root, "")
					if snapshotStage(t, root, "after-next-sweep") != "" {
						t.Error("sweep failed")
					}
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
		})
	}
}

func TestExitPaths(t *testing.T) {
	checkLab(t)
	source := os.Getenv("YOUYU_TEST_APP_DIR")
	meta, e := bundle.Inventory(source, bundle.Windows)
	if e != nil {
		t.Fatal(e)
	}
	entry := filepath.Join(source, "YouYu.exe")
	for i := 0; i < 15; i++ {
		profile := t.TempDir()
		for _, key := range []string{"APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "XDG_RUNTIME_DIR"} {
			t.Setenv(key, profile)
		}
		t.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(profile, "web"))
		for j := 0; j < 3; j++ {
			mode := []string{"post", "app", "close-app"}[(i+j)%3]
			t.Run(fmt.Sprintf("%02d-%d-%s", i, j, mode), func(t *testing.T) {
				t.Log("SIGNAL", mode, "session", j)
				cmd := exec.Command(entry, AcceptArgument)
				cmd.Dir = source
				cmd.Stderr = os.Stderr
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				defer cancel()
				start := time.Now()
				p, e := Start(ctx, cmd, "ready "+meta.Version)
				if e != nil {
					t.Fatal(e)
				}
				mount := time.Now()
				if e = p.Commit(); e != nil {
					t.Fatal(e)
				}
				if e = exec.CommandContext(ctx, entry).Run(); e != nil {
					t.Fatal(e)
				}
				var h windows.Handle
				posted := false
				err := measureWindow(mode, entry, t, uint32(cmd.Process.Pid), start, mount, &h, &posted)
				if h != 0 {
					defer windows.CloseHandle(h)
				}
				if err != nil {
					t.Error(err)
				}
				if !posted {
					exec.CommandContext(ctx, entry, QuitArgument).Run()
				}
				select {
				case e = <-p.done:
					if e != nil {
						t.Error(e)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if e = CheckWebViewIdle(); e != nil {
					t.Error(e)
				}
			})
		}
	}
}

// Force a known browser lifetime with a second, disposable WebView using
// the same test user-data folder. The two hosts have distinct business data.
func TestControlledProfile(t *testing.T) {
	checkLab(t)
	src := os.Getenv("YOUYU_TEST_APP_DIR")
	meta, err := bundle.Inventory(src, bundle.Windows)
	if err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(src, "YouYu.exe")
	for _, seconds := range []int{0, 6, 12} {
		t.Run(fmt.Sprint(seconds), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 42*time.Second)
			defer cancel()
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			profile := func() string {
				dir, e := os.MkdirTemp(os.Getenv("RUNNER_TEMP"), "wb-")
				must(e)
				t.Cleanup(func() { must(removeAllWithRetry(dir)) })
				return dir
			}
			primary := profile()
			second := profile()
			for _, k := range []string{"APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "XDG_RUNTIME_DIR"} {
				t.Setenv(k, primary)
			}
			web := filepath.Join(primary, "YouYu", "WebView2")
			launch := func(dir string, args ...string) *exec.Cmd {
				c := exec.CommandContext(ctx, entry, args...)
				c.Dir = filepath.Dir(src)
				c.Stderr = os.Stderr
				c.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "TEMP="+dir, "TMP="+dir, "XDG_RUNTIME_DIR="+dir)

				return c
			}
			start := func(dir string) *Pending {
				proc, e := Start(ctx, launch(dir, AcceptArgument), "ready "+meta.Version)
				must(e)
				must(proc.Commit())
				return proc
			}
			a := start(primary)
			pid := uint32(a.cmd.Process.Pid)
			h := childOf(t, pid, "msedgewebview2.exe")
			if h == 0 {
				t.Fatal("missing webview process")
			}
			defer windows.CloseHandle(h)
			host, e := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
			must(e)
			defer windows.CloseHandle(host)
			if _, e := os.Stat(filepath.Join(web, "EBWebView")); e != nil {
				t.Log("profile layout", e)
			}
			root := primary
			if seconds == 0 {
				root = second
			}
			sibling := exec.CommandContext(ctx, filepath.Join(filepath.Dir(src), "holder.exe"))
			sibling.Env = append(os.Environ(), "APPDATA="+second, "LOCALAPPDATA="+root, "TEMP="+second, "TMP="+second)
			sibling.Stderr = os.Stderr
			b, e := Start(ctx, sibling, "controller mounted")
			must(e)
			separate := childOf(t, uint32(b.cmd.Process.Pid), "msedgewebview2.exe")
			if separate != 0 {
				defer windows.CloseHandle(separate)
			}
			t.Logf("CONTROL separate browser=%v requested delay=%ds", separate != 0, seconds)
			before := time.Now()
			must(launch(primary, QuitArgument).Run())
			observe := func(label string) (uint32, uint32) {
				x, _ := windows.WaitForSingleObject(host, 0)
				y, _ := windows.WaitForSingleObject(h, 0)
				t.Logf("CONTROL %s at=%v host=%d browser=%d idle=%v", label, time.Since(before), x, y, CheckWebViewIdle())
				return x, y
			}
			remain := func(s int) { time.Sleep(time.Until(before.Add(time.Duration(s) * time.Second))) }
			if seconds == 0 {
				windows.WaitForMultipleObjects([]windows.Handle{host, h}, true, 5000)
				if x, y := observe("independent"); x != 0 || y != 0 || separate == 0 {
					t.Error("invalid control")
				}
			} else {
				remain(5)
				x, y := observe("5s")
				if separate != 0 || x != 258 || y != 258 || !errors.Is(CheckWebViewIdle(), ErrWebViewBusy) {
					t.Error("expected joint wait and protected profile at 5s")
				}
				if seconds > 10 {
					remain(11)
					if x, y := observe("11s"); x != 0 || y != 258 || !errors.Is(CheckWebViewIdle(), ErrWebViewBusy) {
						t.Error("expected protected profile after host timeout")
					}
				}
				remain(seconds)
			}
			must(b.Commit())
			must(<-b.done)
			must(<-a.done)
			state, e := windows.WaitForSingleObject(h, 5000)
			must(e)
			var code uint32
			must(windows.GetExitCodeProcess(h, &code))
			var created, exit, k, u windows.Filetime
			when := func(proc windows.Handle) time.Duration {
				must(windows.GetProcessTimes(proc, &created, &exit, &k, &u))
				return time.Unix(0, exit.Nanoseconds()).Sub(before)
			}
			t.Logf("CONTROL release=%ds GUI=%v browser=%v browserCode=%d", seconds, when(host), when(h), code)
			if state != 0 || code != 0 {
				t.Error("browser failed orderly exit")
			}
			observe("released")
			must(CheckWebViewIdle())
		})
	}
}
