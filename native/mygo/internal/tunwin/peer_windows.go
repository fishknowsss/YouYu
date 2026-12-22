package tunwin

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"golang.org/x/sys/windows"
)

func sameExecutable(h windows.Handle, expected string) bool {
	path := make([]uint16, 32768)
	length := uint32(len(path))
	if windows.QueryFullProcessImageName(h, 0, &path[0], &length) != nil {
		return false
	}
	actual := windows.UTF16ToString(path[:length])
	if !strings.EqualFold(filepath.Clean(actual), filepath.Clean(expected)) {
		return false
	}
	a, e := os.Stat(actual)
	b, f := os.Stat(expected)
	return e == nil && f == nil && a.Mode().IsRegular() && os.SameFile(a, b)
}

func isChild(pid, parent uint32) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var row windows.ProcessEntry32
	row.Size = uint32(unsafe.Sizeof(row))
	for err = windows.Process32First(snap, &row); err == nil; err = windows.Process32Next(snap, &row) {
		if row.ProcessID == pid {
			return row.ParentProcessID == parent
		}
	}
	return false
}

func verifyTarget(parent uint32, target biz.TunnelTarget, exe string) (windows.Handle, error) {
	if _, err := encodeTarget(target); err != nil || target.ProcessID == parent {
		return 0, errPeer
	}
	child, err := peerProcess(target.ProcessID, exe)
	if err != nil {
		return 0, err
	}
	if !isChild(target.ProcessID, parent) || !biz.OwnsTunnelTarget(target) || !alive(child) {
		windows.CloseHandle(child)
		return 0, errPeer
	}
	return child, nil
}

func checkNotReparseDir(dir string) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return errCoreVerify
	}
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return errCoreVerify
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil || attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errCoreVerify
	}
	h, err := windows.CreateFile(
		ptr,
		0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return errCoreVerify
	}
	defer windows.CloseHandle(h)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return errCoreVerify
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errCoreVerify
	}
	return nil
}

func openVerifiedSourceCore(path string) (io.ReadCloser, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, errCoreVerify
	}
	h, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, errCoreVerify
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		_ = windows.CloseHandle(h)
		return nil, errCoreVerify
	}
	size := uint64(info.FileSizeHigh)<<32 | uint64(info.FileSizeLow)
	if size == 0 || size > maxCoreSize {
		_ = windows.CloseHandle(h)
		return nil, errCoreVerify
	}
	return os.NewFile(uintptr(h), path), nil
}

func createPrivateStagedCore(path string) (io.WriteCloser, error) {
	sd, err := windows.SecurityDescriptorFromString(privateFileSDDL)
	if err != nil {
		return nil, errCoreVerify
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, errCoreVerify
	}
	h, err := windows.CreateFile(
		ptr,
		windows.GENERIC_WRITE,
		0,
		&sa,
		windows.CREATE_NEW,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return nil, errCoreVerify
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		_ = windows.CloseHandle(h)
		_ = os.Remove(path)
		return nil, errCoreVerify
	}
	return os.NewFile(uintptr(h), path), nil
}

// Hold a non-writable, non-deletable read handle on the staged executable inside
// the SY/BA private work directory for the lifetime of the relay process.
func lockStagedCore(path string) (*os.File, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, errCoreVerify
	}
	h, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, errCoreVerify
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 ||
		info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		_ = windows.CloseHandle(h)
		return nil, errCoreVerify
	}
	return os.NewFile(uintptr(h), path), nil
}

// stageVerifiedCore streams the bundled core once while verifying SHA-256 and
// writes it into the SY/BA-only private work directory, preventing both app-dir
// DLL hijacking and intermediate directory Junction TOCTOU.
func stageVerifiedCore(srcPath, destDir, digest string) (string, *os.File, error) {
	stagedPath, err := stageVerifiedCoreWith(srcPath, destDir, digest, coreStageOps{
		rejectReparseDir: checkNotReparseDir,
		openSource:       openVerifiedSourceCore,
		createDest:       createPrivateStagedCore,
		removeFile:       os.Remove,
	})
	if err != nil {
		return "", nil, err
	}
	lock, err := lockStagedCore(stagedPath)
	if err != nil {
		_ = os.Remove(stagedPath)
		return "", nil, err
	}
	return stagedPath, lock, nil
}
