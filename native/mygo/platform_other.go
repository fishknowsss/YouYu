//go:build !windows

package main

import (
	"context"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func runPlatformHelper([]string) bool { return false }

func nativeTunnel(ctx context.Context, op string, target biz.TunnelTarget) error {
	if err := ctx.Err(); err != nil && op != "stop" {
		return err
	}
	return tunnelCall(op, target.MixedPort)
}
