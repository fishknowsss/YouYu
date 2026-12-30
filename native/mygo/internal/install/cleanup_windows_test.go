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
		if mode == "collision" {
			if err = os.WriteFile(filepath.Join(stage, retiredHelper), []byte("foreign"), 0600); err != nil {
				j.abort()
				t.Fatal(err)
			}
		}
		if err = j.send("apply", "accepted"); err != nil {
			t.Fatal(err)
		}
		j.pipe.Close()
		if mode == "busy-helper" || mode == "busy-owner" {
			if err = os.WriteFile(filepath.Join(parent, "ready"), []byte(filepath.Base(stage)), 0600); err != nil {
				t.Fatal(err)
			}
			for until := time.Now().Add(3 * time.Second); ; {
				if _, err = os.Stat(filepath.Join(parent, "locked")); err == nil {
					break
				}
				if time.Now().After(until) {
					t.Fatal("missing test reader")
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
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
	for _, mode := range []string{"commit", "abort", "cancel", "substitute", "rollback", "busy-helper", "busy-owner", "collision"} {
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
			var output bytes.Buffer
			cmd.Stdout, cmd.Stderr = &output, &output
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var reader *os.File
			if mode == "busy-helper" || mode == "busy-owner" {
				reader = holdCleanupReader(t, root, mode)
			}
			err = cmd.Wait()
			exited := time.Now()
			t.Logf("owner %s", output.Bytes())
			if reader != nil {
				time.Sleep(125 * time.Millisecond)
				if e := reader.Close(); e != nil {
					t.Fatal(e)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			for until := exited.Add(5 * time.Second); ; {
				stages, err := filepath.Glob(filepath.Join(root, cleanupPrefix+"*"))
				if err != nil {
					t.Fatal(err)
				}
				if mode == "collision" {
					if len(stages) != 1 {
						t.Fatal("lost collision")
					}
					if _, e := os.Lstat(filepath.Join(stages[0], "YouYu.exe")); os.IsNotExist(e) {
						b, e := os.ReadFile(filepath.Join(stages[0], retiredHelper))
						if e != nil || string(b) != "foreign" {
							t.Fatal("overwrote a foreign helper", e)
						}
						break
					}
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

func holdCleanupReader(t *testing.T, root, mode string) *os.File {
	t.Helper()
	var stage string
	for until := time.Now().Add(10 * time.Second); ; {
		if b, e := os.ReadFile(filepath.Join(root, "ready")); e == nil && len(b) > 0 {
			stage = filepath.Join(root, string(b))
			if filepath.Dir(stage) != root || !validCleanupStage(stage) {
				t.Fatal("unsafe test stage")
			}
			break
		}
		if time.Now().After(until) {
			t.Fatal("reader missed the handshake")
		}
		time.Sleep(10 * time.Millisecond)
	}
	name := "cleanup.exe"
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
	if mode == "busy-owner" {
		name = "YouYu.exe"
		share |= windows.FILE_SHARE_DELETE
	}
	f, e := openCleanupFile(filepath.Join(stage, name), windows.GENERIC_READ, share)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, "locked"), nil, 0600); e != nil {
		f.Close()
		t.Fatal(e)
	}
	return f
}

func testUninstallRollback(t *testing.T, root string) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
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
	metadata := filepath.Join(w.dir, "resources", "YouYu.json")
	must(os.WriteFile(metadata, []byte(meta), 0600))
	for _, path := range []string{w.dir, w.exe(), filepath.Dir(metadata), metadata} {
		ownCleanupFixture(t, path)
	}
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

func TestSweepOnlyRetiredHelpers(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	live := filepath.Join(root, "YouYu")
	must(os.Mkdir(live, 0700))
	content := []byte("known executable")
	must(os.WriteFile(filepath.Join(live, "YouYu.exe"), content, 0700))
	stage := func(name string, b []byte) string {
		dir, e := newCleanupStage(root)
		must(e)
		ownCleanupFixture(t, dir)
		if name != "" {
			path := filepath.Join(dir, name)
			must(os.WriteFile(path, b, 0600))
			ownCleanupFixture(t, path)
		}
		return dir
	}
	decimal := filepath.Join(root, cleanupPrefix+"4294967295")
	must(os.Mkdir(decimal, 0700))
	ownCleanupFixture(t, decimal)
	cleaned := []string{decimal, stage("", nil), stage("cleanup.exe", content), stage(retiredHelper, content)}
	kept := []string{stage("YouYu.exe", content), stage("cleanup.exe", []byte("foreign")), stage("notes", content)}
	for _, suffix := range []string{"not-owned", "21342134", "4294967296", "001", strings.Repeat("A", 32)} {
		path := filepath.Join(root, cleanupPrefix+suffix)
		must(os.Mkdir(path, 0700))
		must(os.WriteFile(filepath.Join(path, "cleanup.exe"), content, 0700))
		kept = append(kept, path)
	}
	altered := bytes.Clone(content)
	altered[0] ^= 1
	kept = append(kept, stage("cleanup.exe", altered))
	cleanStaleStagingDirs(root, "")
	for _, dir := range cleaned {
		if _, e := os.Stat(dir); !os.IsNotExist(e) {
			t.Error("stale helper retained", dir, e)
		}
	}
	for _, dir := range kept {
		if entries, e := os.ReadDir(dir); e != nil || len(entries) != 1 {
			t.Error("unverified stage changed", dir, e)
		}
	}
}

// Administrator tokens may default to group ownership on the Windows CI image.
// Model the standard user's files for the positive cleanup cases.
func ownCleanupFixture(t *testing.T, path string) {
	t.Helper()
	token := windows.GetCurrentProcessToken()
	if !token.IsElevated() {
		return
	}
	user, err := token.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, user.User.Sid, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestCleanupStageSafeguards(t *testing.T) {
	root := t.TempDir()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	stage := func() string {
		dir, err := newCleanupStage(root)
		must(err)
		ownCleanupFixture(t, dir)
		return dir
	}
	save := func(path, body string) string {
		must(os.WriteFile(path, []byte(body), 0600))
		return path
	}
	helper := func(dir string) string {
		path := save(filepath.Join(dir, "cleanup.exe"), "known")
		ownCleanupFixture(t, path)
		return path
	}
	want := func(path, body string) {
		t.Helper()
		got, err := os.ReadFile(path)
		if err != nil || string(got) != body {
			t.Fatalf("changed %s: %q %v", filepath.Base(path), got, err)
		}
	}
	reference := save(filepath.Join(root, "YouYu.exe"), "known")
	sweep := func(dir string) { sweepRetiredHelper(dir, reference) }
	dir := stage()
	ads := save(dir+":notes", "directory")
	sweep(dir)
	want(ads, "directory")

	dir = stage()
	f := helper(dir)
	ads = save(f+":notes", "personal")
	sweep(dir)
	want(f, "known")
	info, err := os.Stat(f)
	must(err)
	discardHelper(f, info)
	want(ads, "personal")

	dir = stage()
	f = helper(dir)
	duplicate := filepath.Join(root, "outside")
	must(os.Link(f, duplicate))
	sweep(dir)
	want(f, "known")
	want(duplicate, "known")

	dir = stage()
	f = helper(dir)
	sibling := filepath.Join(dir, "notes")
	sweepKnownStage(dir, func(name string, file *os.File) bool {
		if name != "cleanup.exe" || !isCleanupImage(file, reference, false) {
			t.Fatal("unexpected file")
		}
		save(sibling, "new")
		return true
	})
	sweep(dir)
	want(f, "known")
	want(sibling, "new")

	dir = stage()
	f = helper(dir)
	h, err := openCleanupFile(f, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	must(err)
	defer h.Close()
	sweep(dir)
	want(f, "known")
	must(h.Close())
	sweep(dir)
	sweep(dir)
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatal("inactive helper still present", e)
	}
}
