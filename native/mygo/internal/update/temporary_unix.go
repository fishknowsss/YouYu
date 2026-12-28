//go:build unix

package update

import "os"

func removeTemporary(path string, created os.FileInfo) error {
	now, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if !os.SameFile(now, created) || (!now.IsDir() && (now.Size() != created.Size() || !now.ModTime().Equal(created.ModTime()))) {
		return errResumeUnsafe
	}
	return os.Remove(path)
}
