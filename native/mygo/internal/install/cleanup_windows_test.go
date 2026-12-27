package install

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestRetiringMappedImage(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("YOUYU_CLEANUP_BOUNDARY") != "1" {
		t.Skip("separate Windows process boundary step")
	}
	if mode := os.Getenv("YOUYU_TEST_DISPOSABLE_IMAGE"); mode != "" {
		self, err := os.Executable()
		parent := filepath.Dir(filepath.Dir(self))
		if err != nil || !strings.Contains(parent, "TestRetiringMappedImage") || !strings.EqualFold(self, filepath.Join(parent, "YouYu", "YouYu.exe")) {
			t.Fatal("unexpected fixture")
		}
		if mode == "rollback" {
			testUninstallRollback(t, parent)
			return
		}
		stage, err := newCleanupStage(parent)
		if err != nil {
			t.Fatal(err)
		}
		image := filepath.Join(stage, "YouYu.exe")
		start := time.Now()
		j, err := prepareCleanup(stage)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("ready in %v", time.Since(start))
		if mode == "abort" {
			j.abort()
			return
		}
		if err = os.Rename(self, image); err != nil {
			j.abort()
			t.Fatal(err)
		}
		if err = j.send("check", "verified"); err != nil {
			j.abort()
			t.Fatal(err)
		}
		if mode == "cancel" {
			j.abort()
			return
		}
		if mode == "substitute" {
			if err = os.Rename(image, self); err != nil {
				j.abort()
				t.Fatal(err)
			}
			if err = os.WriteFile(image, []byte("foreign"), 0600); err != nil {
				j.abort()
				t.Fatal(err)
			}
		}
		if err = j.send("apply", "accepted"); err != nil {
			t.Fatal(err)
		}
		j.pipe.Close()
		time.Sleep(120 * time.Millisecond)
		if _, err = os.Stat(image); err != nil {
			t.Fatal("removed too early", err)
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"commit", "abort", "cancel", "substitute", "rollback"} {
		t.Run(mode, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "中文 & ! %TEMP% (1)")
			if err := os.MkdirAll(filepath.Join(root, "YouYu"), 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "YouYu", "YouYu.exe")
			if err := os.WriteFile(path, data, 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(path, "-test.v", "-test.run=^TestRetiringMappedImage$")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "YOUYU_TEST_DISPOSABLE_IMAGE="+mode, "YOUYU_STAGE=foreign", "ComSpec=untrusted", "PSModulePath=invalid")
			out, err := cmd.CombinedOutput()
			t.Logf("owner %s", out)
			if err != nil {
				t.Fatal(err)
			}
			for until := time.Now().Add(5 * time.Second); ; {
				stages, err := filepath.Glob(filepath.Join(root, cleanupPrefix+"*"))
				if err != nil {
					t.Fatal(err)
				}
				keep := mode == "substitute" || mode == "cancel"
				if !keep && len(stages) == 0 {
					break
				}
				if keep && len(stages) == 1 {
					files, e := os.ReadDir(stages[0])
					if e == nil && len(files) == 1 && files[0].Name() == "YouYu.exe" {
						want := data
						if mode == "substitute" {
							want = []byte("foreign")
						}
						got, e := os.ReadFile(filepath.Join(stages[0], "YouYu.exe"))
						if e != nil || !bytes.Equal(got, want) {
							t.Fatal("unowned or uncommitted image changed")
						}
						break
					}
				}
				if time.Now().After(until) {
					t.Fatalf("incorrect stage after %s: %v", mode, stages)
				}
				time.Sleep(25 * time.Millisecond)
			}
			if mode == "abort" || mode == "substitute" || mode == "rollback" {
				if got, err := os.ReadFile(path); err != nil || !bytes.Equal(data, got) {
					t.Fatal("owner lost")
				}
			}
		})
	}
}

func testUninstallRollback(t *testing.T, root string) {
	w := tempLocation(t)
	w.dir = filepath.Join(root, "YouYu")
	w.link = filepath.Join(root, "menu.lnk")
	w.desktopLink = filepath.Join(root, "desktop.lnk")
	w.wantDesktop = true
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	other := filepath.Join(root, "other", "YouYu.exe")
	must(os.Mkdir(filepath.Dir(other), 0700))
	must(os.WriteFile(other, []byte("other"), 0600))
	must(os.Mkdir(filepath.Join(w.dir, "resources"), 0700))
	digest := strings.Repeat("1", 64)
	meta := `{"schema":2,"name":"YouYu","version":"2.4.8","target":"windows-x64","coreSha256":"` + digest + `","sourceSha256":"` + digest + `"}`
	must(os.WriteFile(filepath.Join(w.dir, "resources", "YouYu.json"), []byte(meta), 0600))
	must(w.register("2.4.8"))
	for _, link := range []string{w.link, w.desktopLink} {
		target, e := shortcut(link, "")
		if e != nil || !w.ownsShortcut(target) {
			t.Fatal("literal shortcut target mismatch", e)
		}
	}
	defer w.removeOwnedShortcut(w.desktopLink)
	want, err := os.ReadFile(w.desktopLink)
	must(err)
	var collision string
	done, err := w.removeWithProgress(func(pct int, _ string) {
		if pct != 66 {
			return
		}
		stages, e := filepath.Glob(filepath.Join(root, cleanupPrefix+"*"))
		must(e)
		if len(stages) != 1 {
			t.Fatal("missing stage")
		}
		collision = filepath.Join(stages[0], "files")
		must(os.WriteFile(collision, []byte("preserve"), 0600))
		_, e = shortcut(w.link, other)
		must(e)
	}, func(string) error { t.Fatal("unexpected data cleanup"); return nil })
	if done || err == nil || errors.Is(err, errRollbackIncomplete) || collision == "" {
		t.Fatal("expected rollback", err)
	}
	if ok, e := w.ownsRegistration(); !ok || e != nil {
		t.Fatal("registration lost", e)
	}
	if target, e := shortcut(w.link, ""); e != nil || !samePath(target, other) {
		t.Fatal("unrelated link changed", e)
	}
	if got, e := os.ReadFile(w.desktopLink); e != nil || !bytes.Equal(got, want) {
		t.Fatal("desktop link lost", e)
	}
	if got, e := os.ReadFile(collision); e != nil || string(got) != "preserve" {
		t.Fatal("collision overwritten", e)
	}
	must(os.Remove(collision))
	must(os.Remove(filepath.Dir(collision)))
}

func TestCleanupIsolation(t *testing.T) {
	root := t.TempDir()
	stage, err := newCleanupStage(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("YOUYU_STAGE", "..")
	t.Setenv("ComSpec", "foreign")
	cmd, err := cleanupCommand(stage)
	if err != nil {
		t.Fatal(err)
	}
	system, err := windows.GetSystemDirectory()
	if err != nil || cmd.Path != filepath.Join(system, "cmd.exe") || strings.Contains(cmd.SysProcAttr.CmdLine, root) || strings.Contains(strings.Join(cmd.Env, "\n"), "foreign") || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Fatal("unsafe command")
	}
	for _, name := range []string{"..", "uninstall", cleanupPrefix + strings.Repeat("a", 31) + "&"} {
		if _, err := cleanupCommand(filepath.Join(root, name)); err == nil {
			t.Fatal("invalid stage")
		}
	}
	src := filepath.Join(stage, "sample")
	if err := os.WriteFile(src, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(src, filepath.Join(stage, "link")); err != nil {
		t.Fatal(err)
	}
	if f, err := openCleanupFile(src, windows.GENERIC_READ, windows.FILE_SHARE_READ); !errors.Is(err, errCleanupIdentity) {
		if f != nil {
			f.Close()
		}
		t.Fatal("accepted hardlink", err)
	}
	cmd.Path = filepath.Join(root, "missing.exe")
	if j, err := startCleanup(cmd); err == nil {
		j.abort()
		t.Fatal("missing shell accepted")
	}
}
