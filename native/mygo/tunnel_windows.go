package main

import (
	"context"
	"errors"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/tunwin"
	"golang.org/x/sys/windows"
)

var tunnelController = tunwin.Controller{OnUnexpectedExit: func() {
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine != nil {
		engine.OnTunnelExit()
	}
}}

func runPlatformHelper(args []string) bool {
	if len(args) > 0 && args[0] == tunwin.Argument {
		if len(args) == 2 && productVersion != "" && verification.parse == nil {
			// The caller observes a failed handshake if validation fails.
			_ = tunwin.Serve(args[1], mihomoDigest)
		}
		return true
	}
	// The desktop follows the caller's token (asInvoker). Only the per-user
	// installation handoff and uninstaller require a standard token.
	if len(args) != 1 || verification.parse != nil {
		return false
	}
	switch args[0] {
	case install.AcceptArgument:
		return windows.GetCurrentProcessToken().IsElevated()
	case install.UninstallArgument:
		if windows.GetCurrentProcessToken().IsElevated() {
			showStartupError("请以普通权限卸载 YouYu。")
		} else if err := install.Uninstall(); err != nil {
			showStartupError(err.Error())
		}
		return true
	}
	return false
}

func nativeTunnel(ctx context.Context, op string, target biz.TunnelTarget) error {
	if verifyWindow && op != "stop" {
		return errors.New("验收窗口不会请求系统提权")
	}
	return tunnelController.Call(ctx, op, target)
}
