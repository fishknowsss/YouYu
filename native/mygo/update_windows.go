package main

import (
	"context"
	"os/exec"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

func canApplyUpdate() bool       { return install.IsInstalled() }
func confirmInstallation() error { return install.ConfirmWindows(productVersion) }

func stageUpdate(ctx context.Context, file *update.File, r update.Release) (*install.Pending, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	return install.Start(ctx, exec.Command(file.Path, install.ApplyArgument), "staged "+r.Version)
}
