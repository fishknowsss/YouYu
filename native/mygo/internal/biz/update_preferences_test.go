package biz

import (
	"os"
	"testing"
)

func TestUpdateProxyOnlyPreference(t *testing.T) {
	dir := t.TempDir()
	s := cloudTestService(t, dir, "")
	if only, err := s.UpdateProxyOnly(); err != nil || only {
		t.Fatalf("expected automatic updates by default: %v, %v", only, err)
	}
	pre := callSnapshot(t, s, "getSnapshot", "[]")
	saved := callSnapshot(t, s, "saveSettings", `[{"updateProxyOnly":true},"advanced-save"]`)
	if !saved.Features.UpdateProxyOnly || saved.RouteEpoch != pre.RouteEpoch || saved.Status != pre.Status {
		t.Fatal("update-only preference changed routing or failed to reach the snapshot")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := cloudTestService(t, dir, "")
	if only, err := reopened.UpdateProxyOnly(); err != nil || !only {
		t.Fatalf("lost proxy-only preference at restart: %v, %v", only, err)
	}
	reset := callSnapshot(t, reopened, "resetSettings", `[]`)
	if only, err := reopened.UpdateProxyOnly(); err != nil || only || reset.Features.UpdateProxyOnly {
		t.Fatalf("reset did not restore automatic updates: %v, %v", only, err)
	}
}

func TestUpdateSettingsReadFailureDoesNotPermitDirect(t *testing.T) {
	store := NewSettingsStore(t.TempDir())
	if err := os.WriteFile(store.filePath, []byte(`{"settingsVersion":1,"updateProxyOnly":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := &Service{settings: store}
	if only, err := s.UpdateProxyOnly(); err == nil || !only {
		t.Fatalf("broken settings permitted direct updates: %v, %v", only, err)
	}
}
