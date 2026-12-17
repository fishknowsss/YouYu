package install

import (
	"context"
	"errors"
	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"
)

func processHandle(pid uint32) (windows.Handle, string, error) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, "", err
	}
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err = windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		windows.CloseHandle(h)
		return 0, "", err
	}
	return h, windows.UTF16ToString(buf[:n]), nil
}

func (w windowsLocation) idle() error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	entry := windows.ProcessEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	err = windows.Process32First(snap, &entry)
	for err == nil {
		if entry.ProcessID != windows.GetCurrentProcessId() && strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "YouYu.exe") {
			h, path, e := processHandle(entry.ProcessID)
			if e == nil {
				windows.CloseHandle(h)
				if strings.EqualFold(path, w.exe()) {
					return errors.New("请先从托盘退出 YouYu")
				}
			}
		}
		err = windows.Process32Next(snap, &entry)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	return CheckWebViewIdle()
}

// WindowsSetup is called by the per-user, embedded-payload installer. No
// caller-provided destination or command can be passed to the helper.
func WindowsSetup(data string, version string) int {
	// Both launch modes use the same per-user folders and HKCU registration.
	w, err := location()
	if err != nil {
		return 1
	}
	automatic := len(os.Args) == 2 && os.Args[1] == ApplyArgument
	if !automatic {
		if len(os.Args) != 1 {
			return 1
		}
		if !message("为当前用户安装 YouYu "+version+" 并打开应用？\n\n旧版和个人数据会保留。", windows.MB_YESNO|windows.MB_ICONQUESTION) {
			return 0
		}
	}
	committed := false
	if err = w.apply(strings.NewReader(data), version, automatic, &committed); err != nil {
		if errors.Is(err, ErrWebViewBusy) {
			message(ErrWebViewBusy.Error(), windows.MB_OK|windows.MB_ICONWARNING)
		} else if !automatic || committed {
			text := "未能完成安装。请退出 YouYu 并检查安装位置。"
			if committed {
				text = "新版启动失败，请检查原版本或备份。"
			}
			message(text, windows.MB_OK|windows.MB_ICONWARNING)
		}
		return 1
	}
	return 0
}

func (w windowsLocation) apply(archive io.Reader, version string, automatic bool, committed *bool) error {
	plan := Plan{Target: bundle.Windows, Destination: w.dir, Version: version, Register: w.register, Activate: Launch}
	if automatic {
		parent, path, err := processHandle(uint32(os.Getppid()))
		if err != nil {
			return err
		}
		defer windows.CloseHandle(parent)
		if !strings.EqualFold(path, w.exe()) {
			return errors.New("需要从已安装的应用进行更新")
		}
		plan.Prepared = func() error {
			if err := Confirm("staged " + version); err != nil {
				return err
			}
			status, err := windows.WaitForSingleObject(parent, 15000)
			if err != nil || status != windows.WAIT_OBJECT_0 {
				return errors.New("原版本未退出")
			}
			if err := CheckWebViewIdle(); err != nil {
				return err
			}
			*committed = true
			return nil
		}
		plan.Restore = Relaunch
	} else {
		plan.Prepared = w.idle
	}
	return plan.Apply(context.Background(), archive)
}

// Keep the handle across the acknowledgement. The installer can exit
// immediately after committing, before a second lookup by PID would run.
func ConfirmWindows(version string) error {
	parent, path, lookupErr := processHandle(uint32(os.Getppid()))
	err := Confirm("ready " + version)
	if lookupErr != nil {
		return err
	}
	if err != nil || filepath.Base(path) != "YouYu-"+version+"-x64.exe" {
		windows.CloseHandle(parent)
		return err
	}
	go func() {
		defer windows.CloseHandle(parent)
		status, err := windows.WaitForSingleObject(parent, 30000)
		if err == nil && status == windows.WAIT_OBJECT_0 {
			CleanDownload(path, version)
		}
	}()
	return nil
}
