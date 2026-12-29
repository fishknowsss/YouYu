//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

func applyLoginItemChange(wanted bool, setOpenAtLogin func(bool) error) string {
	if err := setOpenAtLogin(wanted); err != nil {
		return "请在系统设置的登录项中检查 YouYu"
	}
	return ""
}

func leaveInstalledWorkingDir() {}

func cleanupNativeWindowsBeforeExit() {}

func prepareWebViewSession() error { return nil }

func runPlatformHelper(args []string) bool {
	if len(args) == 2 && args[0] == install.ApplyArgument {
		committed := false
		if err := applyMacUpdate(args[1], &committed); err != nil {
			if !committed {
				fmt.Fprintln(os.Stdout, "error", startupMessage(err))
			} else {
				fmt.Fprintln(os.Stderr, "更新安装未完成", startupMessage(err))
			}
			os.Exit(1)
		}
		return true
	}
	return false
}

func nativeTunnel(ctx context.Context, op string, target biz.TunnelTarget) error {
	if err := ctx.Err(); err != nil && op != "stop" {
		return err
	}
	return tunnelCallContext(ctx, op, target)
}

func watchBrowserShutdown()   {}
func captureBrowserShutdown() {}
