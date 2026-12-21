package install

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRemoveUserDataDeletesRealYouYuDirAndSkipsMissing(t *testing.T) {
	configDir := t.TempDir()

	// Missing YouYu directory is silently skipped.
	if err := removeUserData(configDir); err != nil {
		t.Fatalf("missing YouYu dir returned error: %v", err)
	}

	// Real YouYu directory with nested files is cleanly removed, while sibling files stay intact.
	sibling := filepath.Join(configDir, "OtherApp", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(sibling), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sibling, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(configDir, "YouYu")
	if err := os.MkdirAll(filepath.Join(target, "v2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "v2", "settings.json"), []byte(`{"mode":"rule"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := removeUserData(configDir); err != nil {
		t.Fatalf("removeUserData failed: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected %s removed, err=%v", target, err)
	}
	if data, err := os.ReadFile(sibling); err != nil || string(data) != "keep" {
		t.Fatalf("sibling app data affected: data=%q err=%v", data, err)
	}
}

func TestRemoveUserDataRejectsUnsafePathsAndSymlinks(t *testing.T) {
	// Empty, relative, and root paths must be rejected.
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = filepath.VolumeName(t.TempDir()) + string(filepath.Separator)
	}
	for _, bad := range []string{"", ".", "relative/config", root} {
		if err := removeUserData(bad); err == nil {
			t.Fatalf("expected unsafe configDir %q to be rejected", bad)
		}
	}

	// Regular file named YouYu must be rejected and left untouched.
	configDir := t.TempDir()
	fileTarget := filepath.Join(configDir, "YouYu")
	if err := os.WriteFile(fileTarget, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeUserData(configDir); err == nil {
		t.Fatal("expected regular file named YouYu to be rejected")
	}
	if data, err := os.ReadFile(fileTarget); err != nil || string(data) != "keep" {
		t.Fatalf("regular file was altered: %q %v", data, err)
	}

	// Symlink at configDir/YouYu pointing to an external directory must be rejected.
	linkConfigDir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.MkdirAll(victim, 0o700); err != nil {
		t.Fatal(err)
	}
	victimFile := filepath.Join(victim, "important.txt")
	if err := os.WriteFile(victimFile, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(linkConfigDir, "YouYu")
	if err := os.Symlink(victim, linkPath); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires privilege on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if err := removeUserData(linkConfigDir); err == nil {
		t.Fatal("expected symlinked YouYu directory to be rejected")
	}
	if data, err := os.ReadFile(victimFile); err != nil || string(data) != "precious" {
		t.Fatalf("symlink victim was altered: %q %v", data, err)
	}

	// Symlinked configDir itself must be rejected.
	realBase := t.TempDir()
	realYouYu := filepath.Join(realBase, "YouYu")
	if err := os.MkdirAll(realYouYu, 0o700); err != nil {
		t.Fatal(err)
	}
	symBase := filepath.Join(t.TempDir(), "config-link")
	if err := os.Symlink(realBase, symBase); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires privilege on Windows: %v", err)
		}
		t.Fatal(err)
	}
	if err := removeUserData(symBase); err == nil {
		t.Fatal("expected symlinked configDir to be rejected")
	}
	if _, err := os.Stat(realYouYu); err != nil {
		t.Fatalf("target under symlinked configDir was deleted: %v", err)
	}
}
