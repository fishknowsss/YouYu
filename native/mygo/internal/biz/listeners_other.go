//go:build !windows && (!darwin || !cgo)

package biz

// Cross-compilation without the native APIs must never grant admission.
func ownsRuntimePorts(uint32, RuntimePorts) bool { return false }

func ownsRuntimePortsWithLAN(uint32, RuntimePorts, bool) bool { return false }
