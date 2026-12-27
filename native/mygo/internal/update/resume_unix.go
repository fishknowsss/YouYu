//go:build unix

package update

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const resumeOpenFlags = unix.O_NONBLOCK

func resumeLink(fi os.FileInfo) bool { return fi.Mode()&os.ModeSymlink != 0 }
func resumePrivate(fi os.FileInfo) bool {
	stat, ok := fi.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Geteuid()) && fi.Mode().Perm()&0077 == 0
}
func resumeSingle(_ *os.File, fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Nlink == 1
}
func lockResume(f *os.File) error {
	e := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(e, unix.EWOULDBLOCK) {
		return errResumeBusy
	}
	return e
}
