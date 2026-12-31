package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func instanceIdentifier() string { return "studio.youyu.proxy" }

// Explorer and a terminal can inherit different TEMP values. Keep MyGo's
// usual profile endpoint, then use the same directory as the instance lock.
func instanceSocketPath(cache, file string) (string, error) {
	if filepath.IsAbs(cache) {
		local := filepath.Join(cache, "YouYu", file)
		// The profile Temp directory may appear after a background launch.
		if info, err := os.Lstat(local); err == nil && info.Mode()&os.ModeSocket != 0 && len(local) < syscall.UNIX_PATH_MAX {
			return local, nil
		}
		standard := filepath.Join(cache, "Temp", file)
		if info, err := os.Stat(filepath.Dir(standard)); err == nil && info.IsDir() && len(standard) < syscall.UNIX_PATH_MAX {
			return standard, nil
		}
		if len(local) < syscall.UNIX_PATH_MAX {
			return local, nil
		}
		if src, err := windows.UTF16PtrFromString(cache); err == nil {
			var buf [syscall.UNIX_PATH_MAX]uint16
			if n, err := windows.GetShortPathName(src, &buf[0], uint32(len(buf))); err == nil && n > 0 && n < uint32(len(buf)) {
				if path := filepath.Join(windows.UTF16ToString(buf[:n]), "YouYu", file); len(path) < syscall.UNIX_PATH_MAX {
					return path, nil
				}
			}
		}
	}
	// A long profile may lack an 8.3 alias but have a short redirected TEMP.
	if dir := os.TempDir(); filepath.IsAbs(dir) && len(filepath.Join(dir, file)) < syscall.UNIX_PATH_MAX {
		return filepath.Join(dir, file), nil
	}
	if filepath.IsAbs(cache) {
		// A secondary launcher may have no usable TEMP of its own.
		f, err := os.OpenFile(filepath.Join(cache, "YouYu", "."+file+".lock"), os.O_RDWR, 0)
		if err == nil {
			defer f.Close()
			if owner, err := lockInstance(f); err == nil && !owner {
				if socket := registeredSocket(f, file); socket != file {
					return socket, nil
				}
			}
		}
	}
	return "", errors.New("启动通信路径过长，请缩短 Windows 临时目录路径后重试")
}

var allowInstanceForeground = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

func instanceForeground() { allowInstanceForeground.Call(^uintptr(0)) }

func lockInstance(f *os.File) (bool, error) {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}

func staleInstanceSocket(err error) bool {
	return errors.Is(err, windows.WSAECONNREFUSED) || errors.Is(err, os.ErrNotExist)
}

// An elevated token may default to group ownership. Assign only the newly
// bound socket to this user. The reader must never trust a group SID.
func setInstanceSocketOwner(path string, created os.FileInfo) error {
	if created == nil || created.Mode()&os.ModeSocket == 0 {
		return os.ErrInvalid
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES|windows.WRITE_OWNER,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 || !os.SameFile(info, created) {
		return os.ErrInvalid
	}
	var file windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &file); err != nil {
		return err
	}
	if file.NumberOfLinks != 1 {
		return os.ErrInvalid
	}
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, me.User.Sid, nil, nil, nil)
}

// LockFileEx covers byte zero. Publish a fixed-size record after it so
// launchers with another TEMP can still find the owner's Unix socket.
const socketTag = "YouYu1:"

func registerSocket(f *os.File, socket string, created os.FileInfo) {
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info) != nil || info.NumberOfLinks != 1 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return
	}
	entry, err := os.Lstat(f.Name())
	actual, e := f.Stat()
	if err != nil || e != nil || !entry.Mode().IsRegular() || !os.SameFile(entry, actual) {
		return
	}
	var record [len(socketTag) + syscall.UNIX_PATH_MAX]byte
	if actual.Size() != 0 {
		if n, _ := f.ReadAt(record[:], 1); actual.Size() != int64(1+len(record)) || n != len(record) || !bytes.HasPrefix(record[:], []byte(socketTag)) {
			return
		}
		clear(record[:])
	}
	if windows.GetCurrentProcessToken().IsElevated() && !instanceSocketOwnedByUser(socket) && setInstanceSocketOwner(socket, created) != nil {
		return
	}
	copy(record[:], socketTag)
	copy(record[len(socketTag):], socket)
	_, _ = f.WriteAt(record[:], 1)
}

func registeredSocket(f *os.File, fallback string) string {
	if f == nil {
		return fallback
	}
	var record [len(socketTag) + syscall.UNIX_PATH_MAX]byte
	if _, err := f.ReadAt(record[:], 1); err != nil || !bytes.HasPrefix(record[:], []byte(socketTag)) {
		return fallback
	}
	path := string(bytes.TrimRight(record[len(socketTag):], "\x00"))
	if path == fallback || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || filepath.Clean(path) != path || strings.Contains(path[2:], ":") || filepath.Base(path) != filepath.Base(fallback) {
		return fallback
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return fallback
	}
	if !instanceSocketOwnedByUser(path) {
		return fallback
	}
	return path
}

func instanceSocketOwnedByUser(path string) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	me, e := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && e == nil && owner != nil && owner.Equals(me.User.Sid)
}
