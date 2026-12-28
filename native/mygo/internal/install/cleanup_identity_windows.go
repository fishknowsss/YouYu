package install

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	cleanupKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	findFirstStream = cleanupKernel32.NewProc("FindFirstStreamW")
	findNextStream  = cleanupKernel32.NewProc("FindNextStreamW")
)

// Keep the path pinned for this check. A normal file has one unnamed data
// stream. A directory has none; either can have additional named streams.
func cleanupStreamsSafe(path string, directory bool) bool {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	var data struct {
		size int64
		name [windows.MAX_PATH + 36]uint16
	}
	h, _, err := findFirstStream.Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&data)), 0)
	if windows.Handle(h) == windows.InvalidHandle {
		return directory && errors.Is(err, windows.ERROR_HANDLE_EOF)
	}
	defer windows.FindClose(windows.Handle(h))
	if directory || windows.UTF16ToString(data.name[:]) != "::$DATA" {
		return false
	}
	ok, _, err := findNextStream.Call(h, uintptr(unsafe.Pointer(&data)))
	return ok == 0 && errors.Is(err, windows.ERROR_HANDLE_EOF)
}

func cleanupOwnerMatches(h windows.Handle, activeDownload bool) bool {
	token, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	if owner.Equals(token.User.Sid) {
		return true
	}
	// Elevated processes can assign their token's default owner instead of the
	// user SID. This is only for an active download pinned by file ID. A
	// matching group never establishes ownership of a historical artifact.
	if !activeDownload || !windows.GetCurrentProcessToken().IsElevated() {
		return false
	}
	var current struct {
		owner *windows.SID
		data  [256]byte
	}
	var size uint32
	err = windows.GetTokenInformation(windows.GetCurrentProcessToken(), windows.TokenOwner, (*byte)(unsafe.Pointer(&current)), uint32(unsafe.Sizeof(current)), &size)
	return err == nil && current.owner != nil && owner.Equals(current.owner)
}

// Open the entry itself (OPEN_REPARSE_POINT) with READ_CONTROL and keep its
// handle through removal. A failed metadata query must preserve the entry.
func trustedEntry(path string, f *os.File) bool { return checkEntry(path, f, false) }

func checkEntry(path string, f *os.File, activeDownload bool) bool {
	h := windows.Handle(f.Fd())
	var info windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return false
	}
	directory := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	return (directory || info.NumberOfLinks == 1) && cleanupOwnerMatches(h, activeDownload) && cleanupStreamsSafe(path, directory)
}
