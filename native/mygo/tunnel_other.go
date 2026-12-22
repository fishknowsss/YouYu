//go:build !darwin && !windows

package main

import (
	"context"
	"errors"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func tunnelCallContext(_ context.Context, _ string, _ biz.TunnelTarget) error {
	return errors.New("当前平台不支持 TUN")
}

func tunnelRegistration() int { return -1 }

func closeTunnel() {}
