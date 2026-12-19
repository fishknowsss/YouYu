//go:build !windows

package main

import (
	"context"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

func loginConflict(bool) string  { return "" }
func disableLegacyLogin() string { return "" }

func prepareWebViewSession() error { return nil }

func runPlatformHelper(args []string) bool {
	if len(args) == 2 && args[0] == install.ApplyArgument {
		_ = applyMacUpdate(args[1])
		return true
	}
	return false
}

func nativeTunnel(ctx context.Context, op string, target biz.TunnelTarget) error {
	if err := ctx.Err(); err != nil && op != "stop" {
		return err
	}
	return tunnelCallContext(ctx, op, target.MixedPort)
}
