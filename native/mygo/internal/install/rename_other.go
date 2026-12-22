//go:build !windows

package install

import "os"

func renamePath(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func removeAllWithRetry(path string) error {
	return os.RemoveAll(path)
}
