package install

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"testing"
)

func TestInspectTempOwner(t *testing.T) {
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Fatal("hosted only")
	}
	root := t.TempDir()
	t.Setenv("TEMP", root)
	t.Setenv("TMP", root)
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	for _, claim := range []bool{false, true} {
		dir, e := os.MkdirTemp(root, "YouYu-update-")
		must(e)
		p := filepath.Join(dir, "YouYu-2.4.12-x64.exe")
		f, e := os.Create(p)
		must(e)
		_, e = f.WriteString("fixture")
		must(e)
		before, e := f.Stat()
		must(e)
		must(f.Close())
		for _, path := range []string{p, dir} {
			if claim {
				ownCleanupFixture(t, path)
			}
			opened, e := os.Open(path)
			must(e)
			h := windows.Handle(opened.Fd())
			info, e := opened.Stat()
			must(e)
			sd, e := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
			must(e)
			sid, _, e := sd.Owner()
			must(e)
			t.Log("OWNER", "elevated", windows.GetCurrentProcessToken().IsElevated(), "explicit-user", claim, "directory", info.IsDir(), "sameUser", cleanupOwnedByCurrentUser(h), "administrators", sid.IsWellKnown(windows.WinBuiltinAdministratorsSid), "streams", cleanupStreamsSafe(path, info.IsDir()), "mtimeSame", info.ModTime().Equal(before.ModTime()), "sameID", os.SameFile(info, before))
			must(opened.Close())
			if !info.IsDir() {
				info = before
			}
			result := RemoveUpdateArtifact(path, info)
			t.Log("DISCARD", result)
		}
	}
}
