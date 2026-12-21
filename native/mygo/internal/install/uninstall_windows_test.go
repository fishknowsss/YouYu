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
	// Register after temp dirs so LIFO cleanup leaves TempDir before RemoveAll on Windows.
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	t.Setenv("APPDATA", appData)
	userData := filepath.Join(appData, "YouYu", "v2", "settings.json")
	if err := os.MkdirAll(filepath.Dir(userData), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userData, []byte(`{"keep":true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Without a matching uninstall registration, remove fails before commit and
	// user data must remain untouched even when clearUserData is requested.
	committed, err := executeUninstall(context.Background(), w, true, nil)
	if err == nil || committed {
		t.Fatalf("expected unregistered uninstall to fail uncommitted, got committed=%v err=%v", committed, err)
	}
	if data, readErr := os.ReadFile(userData); readErr != nil || string(data) != `{"keep":true}` {
		t.Fatalf("user data was removed despite failed uninstall: data=%q err=%v", data, readErr)
	}
}
