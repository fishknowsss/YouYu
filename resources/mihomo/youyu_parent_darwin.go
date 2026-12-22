// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"os"
	"syscall"
)

// The macOS desktop's managed process gets a lifetime pipe separate from
// stdin (the configuration). No timer, parent PID lookup or helper process.
func init() {
	if os.Getenv("YOUYU_MANAGED_STDIN") != "1" && os.Getenv("YOUYU_PARENT_PIPE") != "1" {
		return
	}
	const fd = 3
	syscall.CloseOnExec(fd)
	if syscall.SetNonblock(fd, true) != nil {
		os.Exit(1)
	}
	owner := os.NewFile(fd, "desktop")
	if info, err := owner.Stat(); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		os.Exit(1)
	}
	go func() {
		var b [1]byte
		_, _ = owner.Read(b[:])
		_ = owner.Close()
		// Use the existing termination path, including executor cleanup.
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
}
