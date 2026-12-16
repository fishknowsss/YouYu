package main

import (
	"context"
	"errors"
	"os/exec"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
	"golang.org/x/sys/windows"
)

func checkUpdateInstall() error {
	// The per-user installer would inherit our token and reject the handoff.
	// Report that before downloading anything or stopping the connection.
	if windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("请先退出 YouYu，以普通权限重新打开后更新")
	}
	if !install.IsInstalled() {
		return errInstallRequired
	}
	return nil
}

func confirmInstallation() error { return install.ConfirmWindows(productVersion) }

func stageUpdate(ctx context.Context, file *update.File, r update.Release) (*install.Pending, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	return install.Start(ctx, exec.Command(file.Path, install.ApplyArgument), "staged "+r.Version)
}
