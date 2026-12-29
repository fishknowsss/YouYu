package install

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

// Run the installed application from a separate image so Windows can retire
// its original directory. Only an inherited read handle crosses the boundary.
func StartContent(ctx context.Context, source, version, metadata string) (*Pending, error) {
	w, err := location()
	if err != nil {
		return nil, err
	}
	return w.startContent(ctx, source, version, metadata)
}

func (w windowsLocation) startContent(ctx context.Context, source, version, metadata string) (*Pending, error) {
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(exe, w.exe()) || !bundle.DesktopVersion(version) {
		return nil, errors.New("需要从已安装的应用进行更新")
	}
	f, err := openCleanupFile(source, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	if err != nil {
		return nil, errors.New("更新文件无效")
	}
	defer f.Close()
	root, err := UpdateTempDir()
	if err != nil {
		return nil, err
	}
	stage, err := newPrivateStage(root, updateStagePrefix)
	if err != nil {
		return nil, err
	}
	// Match the normal installer's name for ConfirmWindows and CleanDownload.
	worker := filepath.Join(stage, "YouYu-"+version+"-x64.exe")
	var created os.FileInfo
	cleanup := func() {
		if created != nil {
			discardHelper(worker, created)
		}
		_ = os.Remove(stage)
	}
	ready := false
	defer func() {
		if !ready {
			cleanup()
		}
	}()
	pin, err := pinCleanupStage(stage)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(pin)
	guard, err := copyCleanupHelper(exe, worker)
	if err != nil {
		return nil, errors.New("无法准备更新助手，请检查文件权限和剩余空间")
	}
	defer guard.Close()
	if created, err = guard.Stat(); err != nil {
		return nil, err
	}
	h := windows.Handle(f.Fd())
	if err = windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		return nil, err
	}
	cmd := exec.Command(worker, ApplyArgument, metadata, strconv.FormatUint(uint64(h), 10))
	cmd.Dir = filepath.Dir(w.dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(h)}}
	child, err := Start(ctx, cmd, "staged "+version)
	if err != nil {
		return nil, err
	}
	child.onAbort = cleanup
	ready = true
	return child, nil
}

func (w windowsLocation) updateOwner(pid uint32, content bool) (windows.Handle, error) {
	if content {
		h, image, err := cleanupOwner(pid, w.exe())
		if err != nil {
			return 0, errors.New("无法确认更新发起进程")
		}
		image.Close()
		return h, nil
	}
	h, path, err := processHandle(pid)
	if err != nil {
		return 0, err
	}
	if !samePath(path, w.exe()) {
		windows.CloseHandle(h)
		return 0, errors.New("需要从已安装的应用进行更新")
	}
	return h, nil
}

func contentFile(handle, version string, content *Content) (*os.File, error) {
	exe, err := os.Executable()
	stage := filepath.Dir(exe)
	invalid := errors.New("更新文件无效")
	if err != nil || content == nil || filepath.Base(exe) != "YouYu-"+version+"-x64.exe" ||
		!samePath(filepath.Dir(stage), os.TempDir()) || !validPrivateStage(stage, updateStagePrefix) {
		return nil, invalid
	}
	id, err := strconv.ParseUint(handle, 10, 64)
	if err != nil || id == 0 {
		return nil, invalid
	}
	h := windows.Handle(id)
	if kind, err := windows.GetFileType(h); err != nil || kind != windows.FILE_TYPE_DISK ||
		windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, 0) != nil {
		return nil, invalid
	}
	f := os.NewFile(uintptr(h), "update")
	if f == nil {
		return nil, invalid
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() != content.Size {
		f.Close()
		return nil, invalid
	}
	return f, nil
}

func ApplyContent(handle, version string, content *Content) {
	w, err := location()
	if err != nil {
		return
	}
	f, err := contentFile(handle, version, content)
	if err != nil {
		return
	}
	defer f.Close()
	w.automaticSetup(f, version, content)
}
