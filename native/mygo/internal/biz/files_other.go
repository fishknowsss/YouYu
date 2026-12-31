//go:build !windows

package biz

import "os"

// A normal read descriptor alone cannot prevent replacement or modification.
func openCoreFile(name string) (*os.File, bool, error) {
	f, err := os.Open(name)
	return f, false, err
}

// Both Mac versions acquire the same per-user MyGo instance lock at startup.
func lockLegacyProfile(string) (func(), error) { return func() {}, nil }

func isRetryableRenameError(error) bool { return false }

func isRecoveryFileBusy(error) bool { return false }
