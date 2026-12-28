package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

// Elevated hosted runner jobs may assign the Administrators group by default.
// Reproduce a normal user's ownership on the isolated test files only.
func claimInstallFixture(t *testing.T, dir string) {
	t.Helper()
	if !windows.GetCurrentProcessToken().IsElevated() {
		return
	}
	u, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		t.Fatal(e)
	}
	if e = filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, u.User.Sid, nil, nil, nil)
	}); e != nil {
		t.Fatal(e)
	}
}

func TestRetiredAppProtections(t *testing.T) {
	for _, kind := range []string{"hardlink", "file-stream", "dir-stream", "extra", "renamed"} {
		t.Run(kind, func(t *testing.T) {
			parent := t.TempDir()
			dir := filepath.Join(parent, "files")
			makeProtectedInstall(t, dir)
			product, e := bundle.ReadProduct(dir, bundle.Windows)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.Remove(filepath.Join(dir, "YouYu.exe")); e != nil {
				t.Fatal(e)
			}
			if e = inspectRetiredApp(dir, &product); e != nil {
				t.Fatal(e)
			}
			item := filepath.Join(dir, "resources", "web", "index.html")
			check := item
			switch kind {
			case "hardlink":
				e = os.Link(item, filepath.Join(parent, "link.html"))
			case "file-stream":
				check = item + ":secret"
				e = os.WriteFile(check, []byte("note"), 0600)
			case "dir-stream":
				check = dir + ":secret"
				e = os.WriteFile(check, []byte("note"), 0600)
			case "extra":
				check = filepath.Join(dir, "resources", "secret-LICENSE.txt")
				e = os.WriteFile(check, []byte("note"), 0600)
			case "renamed":
				check = filepath.Join(dir, "resources", "web", "assets", "index-BbCdEf02.js")
				e = os.WriteFile(check, []byte("note"), 0600)
			}
			if e != nil {
				t.Fatal(e)
			}
			claimInstallFixture(t, dir)
			prior, e := os.ReadFile(check)
			if e != nil {
				t.Fatal(e)
			}
			if e = removeRetiredApp(dir, &product); e == nil {
				t.Fatal("unsafe tree removed")
			}
			if got, err := os.ReadFile(check); err != nil || string(got) != string(prior) {
				t.Fatal("file changed", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "resources", "YouYu.json")); err != nil {
				t.Fatal("partial retirement", err)
			}
		})
	}
}
