package update

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

const resumeOpenFlags = 0

func resumeLink(fi os.FileInfo) bool {
	info, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return !ok || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// The cache inherits its ACL from the current user's LocalAppData.
func resumePrivate(fi os.FileInfo) bool { return !resumeLink(fi) }
func resumeSingle(f *os.File, _ os.FileInfo) bool {
	var info windows.ByHandleFileInformation
	return windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info) == nil && info.NumberOfLinks == 1 && info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0
}
func lockResume(f *os.File) error {
	e := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(e, windows.ERROR_LOCK_VIOLATION) {
		return errResumeBusy
	}
	return e
}
