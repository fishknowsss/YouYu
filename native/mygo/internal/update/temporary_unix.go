//go:build unix

package update

import (
	"os"
	"path/filepath"
)

func newDownloadDir() (string, error) {
	tmp := os.TempDir()
	dir, err := filepath.EvalSymlinks(tmp)
	if err != nil || !filepath.IsAbs(dir) {
		return "", errResumeUnsafe
	}
	if dir != filepath.Clean(tmp) {
		want, err := temporaryInfo(tmp)
		if err != nil {
			return "", err
		}
		got, err := os.Lstat(dir)
		if err != nil || !got.IsDir() || !os.SameFile(want, got) {
			return "", errResumeUnsafe
		}
	}
	return os.MkdirTemp(dir, "YouYu-update-")
}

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
