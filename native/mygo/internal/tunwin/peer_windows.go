package tunwin

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
	if !isChild(target.ProcessID, parent) || !biz.OwnsLoopbackListener(target.ProcessID, target.MixedPort, false) ||
		!biz.OwnsLoopbackListener(target.ProcessID, target.MixedPort, true) || !biz.OwnsLoopbackListener(target.ProcessID, target.DNSPort, true) || !alive(child) {
		windows.CloseHandle(child)
		return 0, errPeer
	}
	return child, nil
}

// Hold a non-writable, non-deletable read handle for the lifetime of the
// verified executable. Only the path fixed relative to this app is accepted.
func lockVerifiedCore(path, digest string) (*os.File, error) {
	bad := errors.New("内核校验失败")
	if len(digest) != 64 || !filepath.IsAbs(path) {
		return nil, bad
	}
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, bad
	}
	h, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, bad
	}
	f := os.NewFile(uintptr(h), path)
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 128<<20 {
		f.Close()
		return nil, bad
	}
	sum := sha256.New()
	if _, err = io.Copy(sum, f); err != nil || hex.EncodeToString(sum.Sum(nil)) != digest {
		f.Close()
		return nil, bad
	}
	return f, nil
}
