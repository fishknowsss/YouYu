package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func resumeTestDirectory(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(t.TempDir(), "updates-")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func resumeTestRelease(s string) Release {
	return Release{SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(s))), Size: int64(len(s))}
}
func resumeTestOpen(t *testing.T, root string, r Release, n int64) *partialFile {
	t.Helper()
	p, err := openResume(t.Context(), root, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.close(true) })
	if pos, err := p.file.Seek(0, io.SeekCurrent); err != nil || pos != n {
		t.Fatalf("unexpected checkpoint position %d, want %d: %v", pos, n, err)
	}
	return p
}
func resumeTestWrite(t *testing.T, p *partialFile, s string) {
	t.Helper()
	if _, err := p.file.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func TestResumeCrashRecovery(t *testing.T) {
	const helper = "YOUYU_ISOLATED_RESUME_WRITER"
	const payload = "sample update after interrupt"
	r := resumeTestRelease(payload)
	if root := os.Getenv(helper); root != "" {
		p := resumeTestOpen(t, root, r, 0)
		resumeTestWrite(t, p, payload[:10])
		fmt.Println("ready")
		time.Sleep(time.Minute)
		return
	}
	root := filepath.Join(t.TempDir(), "cache", "updates")
	if hasPartial(root, r) {
		t.Fatal("unexpected cached body")
	}
	if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("query created cache")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestResumeCrashRecovery$")
	cmd.Env = append(os.Environ(), helper+"="+root)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatal("writer startup", line, err)
	}
	if p, err := openResume(t.Context(), root, r); p != nil || !errors.Is(err, errResumeBusy) {
		t.Fatal("locked checkpoint was opened", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if cmd.Wait() == nil {
		t.Fatal("expected interrupted child")
	}
	if !hasPartial(root, r) {
		t.Fatal("unflushed process checkpoint unavailable")
	}
	p := resumeTestOpen(t, root, r, 10)
	resumeTestWrite(t, p, payload[10:])
	if err := p.close(true); err != nil {
		t.Fatal(err)
	}
	if !hasPartial(root, r) {
		t.Fatal("complete checkpoint unavailable")
	}
	p = resumeTestOpen(t, root, r, r.Size)
	dest := filepath.Join(resumeTestDirectory(t), "verified")
	if err := p.finish(dest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dest); err != nil || string(b) != payload {
		t.Fatalf("staged bytes %q: %v", b, err)
	}
	if hasPartial(root, r) {
		t.Fatal("cache survived successful move")
	}
}

func TestResumeRetention(t *testing.T) {
	root := resumeTestDirectory(t)
	keep := filepath.Join(root, "unrelated.part")
	if err := os.WriteFile(keep, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	for i, s := range []string{"stale", "prior", "patch", "full"} {
		r := resumeTestRelease(s)
		p := resumeTestOpen(t, root, r, 0)
		resumeTestWrite(t, p, s[:2])
		if err := p.close(true); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-time.Duration(4-i) * time.Hour)
		if i == 0 {
			when = when.Add(-resumeLifetime)
		}
		if err := os.Chtimes(filepath.Join(root, resumeName(r)), when, when); err != nil {
			t.Fatal(err)
		}
		if hasPartial(root, r) != (i != 0) {
			t.Fatal("expiry", s)
		}
	}
	for i, s := range []string{"stale", "prior", "patch", "full"} {
		if hasPartial(root, resumeTestRelease(s)) != (i > 1) {
			t.Fatal("wrong retention", s)
		}
	}
	p := resumeTestOpen(t, root, resumeTestRelease("full"), 2)
	if err := p.close(false); err != nil {
		t.Fatal(err)
	}
	if hasPartial(root, resumeTestRelease("full")) {
		t.Fatal("discarded bytes survived")
	}
	if got, err := os.ReadFile(keep); err != nil || string(got) != "private" {
		t.Fatal("unrelated bytes touched", err)
	}
}

func TestResumeStagingFailures(t *testing.T) {
	root := resumeTestDirectory(t)
	dest := filepath.Join(resumeTestDirectory(t), "verified")
	r := resumeTestRelease("correct")
	if err := os.WriteFile(dest, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	p := resumeTestOpen(t, root, r, 0)
	resumeTestWrite(t, p, "correct")
	if err := p.finish(dest); err == nil {
		t.Fatal("overwrote destination")
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "unrelated" {
		t.Fatal("existing bytes touched", err)
	}
	if !hasPartial(root, r) {
		t.Fatal("failed staging lost source")
	}
	p = resumeTestOpen(t, root, r, r.Size)
	if _, err := p.file.WriteAt([]byte("X"), 1); err != nil {
		t.Fatal(err)
	}
	if err := p.finish(dest + "2"); !errors.Is(err, errDamaged) {
		t.Fatal("changed data staged", err)
	}
	if hasPartial(root, r) {
		t.Fatal("damaged data kept")
	}
	if _, err := os.Stat(dest + "2"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("leaked destination", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	p, err := openResume(ctx, root, r)
	if err != nil {
		t.Fatal(err)
	}
	resumeTestWrite(t, p, "first")
	cancel()
	if err := p.finish(dest + "3"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := openResume(ctx, root, r); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	p = resumeTestOpen(t, root, r, 5)
	resumeTestWrite(t, p, "more than fits")
	if err := p.close(true); err != nil {
		t.Fatal(err)
	}
	if hasPartial(root, r) {
		t.Fatal("oversized data kept")
	}
}

func cannotSymlink(err error) bool {
	// On Windows a non-developer account needs SeCreateSymbolicLinkPrivilege.
	return runtime.GOOS == "windows" && (errors.Is(err, syscall.Errno(1314)) || errors.Is(err, os.ErrPermission))
}

func TestResumeIgnoresLinksAndReplacement(t *testing.T) {
	for _, link := range []struct {
		name string
		make func(string, string) error
	}{{"symlink", os.Symlink}, {"hardlink", os.Link}} {
		t.Run(link.name, func(t *testing.T) {
			root := resumeTestDirectory(t)
			src := filepath.Join(t.TempDir(), "private")
			if err := os.WriteFile(src, []byte("outside"), 0600); err != nil {
				t.Fatal(err)
			}
			r := resumeTestRelease("good")
			if err := link.make(src, filepath.Join(root, resumeName(r))); err != nil {
				if link.name == "symlink" && cannotSymlink(err) {
					t.Skip("symlinks unavailable")
				}
				t.Fatal(err)
			}
			if hasPartial(root, r) {
				t.Fatal("link mistaken for a resume")
			}
			if p, err := openResume(t.Context(), root, r); p != nil || err == nil {
				t.Fatal("opened linked destination")
			}
			p := resumeTestOpen(t, root, resumeTestRelease("next"), 0)
			if err := p.close(false); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(src); err != nil || string(got) != "outside" {
				t.Fatal("link target touched", err)
			}
		})
	}
	t.Run("parent", func(t *testing.T) {
		base := t.TempDir()
		outside := t.TempDir()
		link := filepath.Join(base, "redirect")
		if err := os.Symlink(outside, link); err != nil {
			if cannotSymlink(err) {
				t.Skip("symlinks unavailable")
			}
			t.Fatal(err)
		}
		if _, err := openResume(t.Context(), filepath.Join(link, "updates"), resumeTestRelease("test")); err == nil {
			t.Fatal("used linked directory")
		}
		if files, err := os.ReadDir(outside); err != nil || len(files) != 0 {
			t.Fatal("followed link", err)
		}
	})
	t.Run("replacement", func(t *testing.T) {
		root := resumeTestDirectory(t)
		r := resumeTestRelease("next")
		dest := filepath.Join(root, resumeName(r))
		p := resumeTestOpen(t, root, r, 0)
		if err := os.Rename(dest, dest+".old"); err != nil {
			if errors.Is(err, os.ErrPermission) {
				t.Skip("OS prevents rename during write")
			}
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte("replacement"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := p.close(false); !errors.Is(err, errResumeUnsafe) {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(dest); err != nil || string(got) != "replacement" {
			t.Fatal("replacement removed", err)
		}
	})
}

func TestResumeFirstWriter(t *testing.T) {
	root := filepath.Join(t.TempDir(), "cache")
	const n = 8
	type writer struct {
		p   *partialFile
		err error
	}
	done := make(chan writer, n)
	start := make(chan struct{})
	r := resumeTestRelease("test")
	for range n {
		go func() {
			<-start
			p, err := openResume(t.Context(), root, r)
			done <- writer{p, err}
		}()
	}
	close(start)
	holders := 0
	for range n {
		result := <-done
		if result.err == nil {
			holders++
			defer result.p.close(false)
		} else if !errors.Is(result.err, errResumeBusy) {
			t.Errorf("unexpected writer: %v", result.err)
		}
	}
	if holders != 1 {
		t.Fatalf("simultaneous writers %d", holders)
	}
}
