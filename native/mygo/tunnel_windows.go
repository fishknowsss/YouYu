package main

import (
	"context"
	"errors"
	"os"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/tunwin"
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
	if len(args) > 0 && args[0] == install.ApplyArgument {
		if len(args) == 3 && verification.parse == nil && updatePublicKey != "" {
			applyWindowsContent(args[1], args[2])
		}
		return true
	}
	if len(args) == 1 && args[0] == install.CleanupArgument {
		if verification.parse == nil {
			os.Exit(install.FinishUninstall())
		}
		return true
	}
	if len(args) > 0 && args[0] == tunwin.Argument {
		if len(args) == 2 && productVersion != "" && verification.parse == nil {
			// The caller observes a failed handshake if validation fails.
			_ = tunwin.Serve(args[1], mihomoDigest)
		}
		return true
	}
	if len(args) == 1 && args[0] == install.UninstallArgument && verification.parse == nil {
		if err := install.Uninstall(); err != nil {
			showStartupError(err.Error())
		}
		return true
	}
	return false
}

func tunnelRegistration() int { return -1 }

func nativeTunnel(ctx context.Context, op string, target biz.TunnelTarget) error {
	if verifyWindow && op != "stop" {
		return errors.New("验收窗口不会请求系统提权")
	}
	return tunnelController.Call(ctx, op, target)
}

func closeTunnel() { _ = tunnelController.Close() }
