package update

import (
	"os"
	"path/filepath"
	"testing"
)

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
