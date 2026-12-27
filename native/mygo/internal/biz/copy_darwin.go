package biz

import (
	"bytes"
	"os"

	"golang.org/x/sys/unix"
)

// APFS clones an already synced file into a separate inode. Check the clone
// before publishing it, as a cached download may have changed or disappeared.
func copyCommitted(src, dst string, data []byte) error {
	file, err := os.OpenFile(src, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return writeFileAtomic(dst, data)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) || info.Mode().Perm() != 0600 {
		return writeFileAtomic(dst, data)
	}
	tmp := dst + "." + randomHex(8) + ".tmp"
	if unix.Fclonefileat(int(file.Fd()), unix.AT_FDCWD, tmp, 0) == nil {
		if saved, err := regularFile(tmp, int64(len(data))); err == nil && bytes.Equal(saved, data) {
			if err := renameFileAtomic(tmp, dst, isRetryableRenameError); err == nil {
				return nil
			}
		}
		_ = os.Remove(tmp)
	}
	return writeFileAtomic(dst, data)
}
