//go:build !darwin && !windows

package main

import (
	"context"
	"errors"
)

func tunnelCallContext(_ context.Context, op string, port int) error {
	return errors.New("当前平台不支持 TUN")
}

func tunnelRegistration() int { return -1 }

func closeTunnel() {}
