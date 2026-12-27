package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

func currentApp() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

func canApplyUpdate() bool       { return install.IsInstalled() }
func confirmInstallation() error { return install.ConfirmWindows(productVersion) }

func stageUpdate(ctx context.Context, file *update.File, r update.Release) (*install.Pending, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if file.Content != nil {
		defer file.Remove()
		return install.StartContent(ctx, file.Path, r.Version, workerMetadata(r, file.Content))
	}
	cmd := exec.Command(file.Path, install.ApplyArgument)
	// Avoid inheriting %LOCALAPPDATA%\Programs\YouYu from shortcut launches or
	// holding the per-download temp directory during CleanDownload.
	if dir := os.TempDir(); dir != "" {
		cmd.Dir = dir
	} else {
		cmd.Dir = filepath.Dir(file.Path)
	}
	return install.Start(ctx, cmd, "staged "+r.Version)
}

func applyWindowsContent(raw, handle string) {
	r, content, err := verifyWorkerMetadata(raw, bundle.Windows, productVersion, updatePublicKey)
	if err != nil || content == nil {
		return
	}
	install.ApplyContent(handle, r.Version, content)
}
