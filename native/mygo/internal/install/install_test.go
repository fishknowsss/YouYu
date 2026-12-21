package install

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func TestPlanBeforeInspectRunsUnderLockAndRollsBack(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "YouYu.app")
	var ran, rolledBack bool
	p := Plan{
		Destination: dest,
		Target:      bundle.Mac,
		Version:     "2.0.2",
		BeforeInspect: func() (func() error, error) {
			ran = true
			return func() error {
				rolledBack = true
				return nil
			}, nil
		},
		Activate: func(context.Context, string, string) error { return nil },
	}
	// Invalid archive forces Apply to fail after BeforeInspect succeeds; rollback must run.
	err := p.Apply(context.Background(), bytes.NewReader([]byte("not-a-valid-bundle")))
	if err == nil {
		t.Fatal("expected invalid archive to fail Apply")
	}
	if !ran || !rolledBack {
		t.Fatalf("BeforeInspect ran=%v rolledBack=%v, want both true", ran, rolledBack)
	}

	// Failure inside BeforeInspect itself aborts cleanly without inspecting Destination.
	boom := errors.New("pre-check failed")
	p.BeforeInspect = func() (func() error, error) {
		return nil, boom
	}
	if err := os.WriteFile(dest, []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := p.Apply(context.Background(), bytes.NewReader(nil)); !errors.Is(got, boom) {
		t.Fatalf("expected BeforeInspect error %v, got %v", boom, got)
	}
}

func TestInspectIfPresentToleratesExtraFilesAndRejectsNonDir(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "YouYu")
	if err := os.MkdirAll(filepath.Join(dest, "resources"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "YouYu.exe"), []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := `{"schema":2,"name":"YouYu","version":"2.0.4","target":"windows-x64","coreSha256":"` +
		`0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","sourceSha256":"` +
		`0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`
	if err := os.WriteFile(filepath.Join(dest, "resources", "YouYu.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "desktop.ini"), []byte("shell"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := inspectIfPresent(dest, bundle.Windows)
	if err != nil || got == nil || got.Version != "2.0.4" {
		t.Fatalf("expected extra OS file to be tolerated, got=%v err=%v", got, err)
	}

	fileDest := filepath.Join(parent, "not-a-dir")
	if err := os.WriteFile(fileDest, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectIfPresent(fileDest, bundle.Windows); err == nil {
		t.Fatal("expected regular file to be rejected")
	}
}
