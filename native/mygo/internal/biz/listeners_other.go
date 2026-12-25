//go:build !windows && (!darwin || !cgo)

package biz

import (
	"errors"
	"syscall"
)

// Cross-compilation without the native APIs must never grant admission.
func OwnsTunnelTarget(TunnelTarget) bool { return false }

func hasLoopbackShadowListener(int) bool { return false }

func isAddrFamilyUnsupported(err error) bool {
	return errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EPROTONOSUPPORT)
}

func isPortRetryableError(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.EACCES)
}

func ownsRuntimePorts(uint32, RuntimePorts) bool { return false }

func ownsRuntimePortsWithLAN(uint32, RuntimePorts, bool) bool { return false }
