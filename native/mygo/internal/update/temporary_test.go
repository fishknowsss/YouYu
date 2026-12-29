package update

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func TestResumeInRedirectedTemp(t *testing.T) {
	root := t.TempDir()
	cache := resumeTestDirectory(t)
	real, alias := filepath.Join(root, "real"), filepath.Join(root, "alias")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/d", "/c", "mklink", "/J", "alias", "real")
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create temporary junction: %v %s", err, output)
		}
	} else if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(key, alias)
	}
	const body = "cached installer bytes"
	key, r := signedTestRelease(t, bundle.Windows, "2.4.7", body)
	c := New(key, r.Target).ForInstallation("2.4.6", "", cache)
	defer c.Close()
	c.http.Transport = rejectTransport{t}
	p := resumeTestOpen(t, cache, r, 0)
	resumeTestWrite(t, p, body[:5])
	if err := p.close(true); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := c.Download(ctx, Offer{r}, func(_, _ int64) { cancel() }); err != context.Canceled {
		t.Fatal("cancel during resume", err)
	}
	p = resumeTestOpen(t, cache, r, 5)
	resumeTestWrite(t, p, body[5:])
	if err := p.close(true); err != nil {
		t.Fatal(err)
	}
	requireDownload(t, c, r, body)
	if files, err := os.ReadDir(real); err != nil || len(files) != 0 || hasPartial(cache, r) {
		t.Fatal("linked TEMP staging not retired", files, err)
	}
}

func TestDownloadRemovalPreservesUnownedFiles(t *testing.T) {
	tmp := t.TempDir()
	for _, key := range []string{"TEMP", "TMP", "TMPDIR"} {
		t.Setenv(key, tmp)
	}
	t.Run("completed", func(t *testing.T) {
		dir, e := os.MkdirTemp(tmp, "YouYu-update-")
		if e != nil {
			t.Fatal(e)
		}
		path := filepath.Join(dir, "YouYu-2.4.12-x64.exe")
		if e = os.WriteFile(path, []byte("installer"), 0600); e != nil {
			t.Fatal(e)
		}
		id, e := temporaryInfo(dir)
		if e != nil {
			t.Fatal(e)
		}
		f, e := (&File{Path: path, dir: dir, dirID: id}).ready()
		if e != nil {
			t.Fatal(e)
		}
		if e = f.Remove(); e != nil {
			t.Fatal(e)
		}
		if _, e = os.Stat(dir); !os.IsNotExist(e) {
			t.Fatal("active download retained", e)
		}
		if e = f.Remove(); e != nil {
			t.Fatal("cleanup was not idempotent", e)
		}
	})
	for _, action := range []string{"sibling", "replacement", "directory"} {
		t.Run(action, func(t *testing.T) {
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			dir, e := os.MkdirTemp(tmp, "YouYu-update-")
			must(e)
			path := filepath.Join(dir, "application.tar")
			must(os.WriteFile(path, []byte("original"), 0600))
			id, e := temporaryInfo(dir)
			must(e)
			f, e := (&File{Path: path, dir: dir, dirID: id}).ready()
			must(e)
			other := path
			switch action {
			case "sibling":
				other = filepath.Join(dir, "notes")
			case "replacement":
				must(os.Rename(path, path+".original"))
			case "directory":
				must(os.Rename(dir, dir+".original"))
				must(os.Mkdir(dir, 0700))
			}
			must(os.WriteFile(other, []byte("personal"), 0600))
			_ = f.Remove()
			if b, e := os.ReadFile(other); e != nil || string(b) != "personal" {
				t.Fatalf("unrelated bytes removed: %v %q", e, b)
			}
		})
	}
}
