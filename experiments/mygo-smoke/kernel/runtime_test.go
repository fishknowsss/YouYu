package kernel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testOptions(t *testing.T) Options {
	t.Helper()
	// No fake network process. Cancellation tests stop before binary execution.
	dir := t.TempDir()
	binary := filepath.Join(dir, "binary")
	data := []byte("not executable; config generation must be canceled first")
	if err := os.WriteFile(binary, data, 0600); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(data)
	return Options{Binary: binary, BinarySHA256: hex.EncodeToString(hash[:]), Version: "1.19.28", WorkDir: filepath.Join(dir, "work"), ConfigBuilder: func(context.Context, Settings, Ports, string) ([]byte, error) {
		return nil, errors.New("unused builder")
	}}
}
func localSettings(t *testing.T) Settings {
	t.Helper()
	path := filepath.Join(t.TempDir(), "local.yaml")
	if err := os.WriteFile(path, []byte("proxies: []"), 0600); err != nil {
		t.Fatal(err)
	}
	return Settings{SubscriptionPath: path, Mode: "rule"}
}
func TestSettingsPersistenceAndInvalidInput(t *testing.T) {
	options := testOptions(t)
	r, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s := localSettings(t)
	if _, err := r.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	bad := s
	bad.Mode = "unrecognized"
	if _, err := r.SaveSettings(bad); err == nil {
		t.Fatal("accepted invalid mode")
	}
	bad = s
	bad.SubscriptionPath = "relative.yaml"
	if _, err := r.SaveSettings(bad); err == nil {
		t.Fatal("accepted relative subscription path")
	}
	reloaded, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	if reloaded.Snapshot().Settings != s {
		t.Fatal("valid settings overwritten by rejected input")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveSettings(s); err == nil {
		t.Fatal("accepted settings after Close")
	}
}
func TestStopCancelsPendingStart(t *testing.T) {
	options := testOptions(t)
	entered := make(chan struct{})
	options.ConfigBuilder = func(ctx context.Context, _ Settings, _ Ports, _ string) ([]byte, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	r, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.SaveSettings(localSettings(t)); err != nil {
		t.Fatal(err)
	}
	started := make(chan error, 1)
	go func() { _, err := r.Start(context.Background()); started <- err }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("builder was not entered")
	}
	stopped := make(chan error, 1)
	go func() { _, err := r.Stop(); stopped <- err }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Stop did not cancel pending start")
	}
	if err := <-started; err == nil {
		t.Fatal("canceled start succeeded")
	}
	if r.Snapshot().Status != "stopped" {
		t.Fatal("canceled startup revived the core")
	}
}
func TestBinaryIntegrityBeforeGeneration(t *testing.T) {
	options := testOptions(t)
	called := false
	options.ConfigBuilder = func(context.Context, Settings, Ports, string) ([]byte, error) { called = true; return nil, nil }
	r, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.SaveSettings(localSettings(t)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(options.Binary, []byte("changed after installation"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Start(context.Background()); err == nil || called {
		t.Fatal("modified binary reached config generation")
	}
}
