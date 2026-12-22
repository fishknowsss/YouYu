//go:build windows

package install

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDialogScaleAndRGB(t *testing.T) {
	if got := scalePx(468, 96); got != 468 {
		t.Fatalf("scalePx(468, 96) = %d, want 468", got)
	}
	if got := scalePx(468, 144); got != 702 {
		t.Fatalf("scalePx(468, 144) = %d, want 702", got)
	}
	if got := scalePx(264, 192); got != 528 {
		t.Fatalf("scalePx(264, 192) = %d, want 528", got)
	}
	if got := rgb(245, 246, 250); got != uintptr(245|(246<<8)|(250<<16)) {
		t.Fatalf("unexpected rgb value: %#x", got)
	}
}

func TestExecuteUninstallPreservesUserDataOnRemoveFailure(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	w := tempLocation(t)
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	appData := t.TempDir()
	localAppData := t.TempDir()
	// Register after temp dirs so LIFO cleanup leaves TempDir before RemoveAll on Windows.
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	t.Setenv("APPDATA", appData)
	t.Setenv("LOCALAPPDATA", localAppData)
	userData := filepath.Join(appData, "YouYu", "v2", "settings.json")
	cacheData := filepath.Join(localAppData, "YouYu", "WebView2", "state")
	for p, content := range map[string]string{userData: `{"keep":true}`, cacheData: "webview"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Without a matching uninstall registration, remove fails before commit and
	// user data (both APPDATA and LOCALAPPDATA) must remain untouched.
	committed, err := executeUninstall(context.Background(), w, true, nil)
	if err == nil || committed {
		t.Fatalf("expected unregistered uninstall to fail uncommitted, got committed=%v err=%v", committed, err)
	}
	if data, readErr := os.ReadFile(userData); readErr != nil || string(data) != `{"keep":true}` {
		t.Fatalf("user data was removed despite failed uninstall: data=%q err=%v", data, readErr)
	}
	if data, readErr := os.ReadFile(cacheData); readErr != nil || string(data) != "webview" {
		t.Fatalf("local cache data was removed despite failed uninstall: data=%q err=%v", data, readErr)
	}
}
