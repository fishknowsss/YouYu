//go:build !windows && (!darwin || !cgo)

package main

import "context"

func prepareCodexLaunch(context.Context) (func(string) error, error) {
	return nil, errCodexMissing
}
