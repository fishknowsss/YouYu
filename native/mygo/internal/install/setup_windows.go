package install

import (
	"context"
	"errors"
	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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
			h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
			if e != nil {
				// An elevated legacy YouYu.exe can return ERROR_ACCESS_DENIED
				// to a per-user installer; never treat that as idle.
				if errors.Is(e, windows.ERROR_ACCESS_DENIED) {
					return errors.New("请先从托盘退出 YouYu")
				}
			} else {
				buf := make([]uint16, 32768)
				n := uint32(len(buf))
				qerr := windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
				windows.CloseHandle(h)
				// 1.x and 2.x use the same image name. Treat either location
				// as active so a legacy process cannot keep the old directory
				// locked while the new setup is replacing it.
				if qerr != nil || strings.EqualFold(filepath.Base(windows.UTF16ToString(buf[:n])), "YouYu.exe") {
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

// A 1.x Electron install can occupy the 2.x per-user directory while still
// lacking the authenticated MyGo inventory. Move that complete tree aside as
// one unit, then let the normal atomic installer take the directory name.
// The old tree is retained for rollback or manual recovery.
func (w windowsLocation) moveLegacyAside() (string, error) {
	dirInfo, err := os.Lstat(w.dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if !dirInfo.IsDir() {
		return "", errors.New("安装目录含其他文件，已保留原件")
	}
	if _, err := bundle.Inventory(w.dir, bundle.Windows); err == nil {
		return "", nil
	}
	image := filepath.Join(w.dir, "YouYu.exe")
	info, err := os.Lstat(image)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("安装目录含其他文件，已保留原件")
	}
	archive := filepath.Join(filepath.Dir(w.dir), ".YouYu-legacy-"+strconv.FormatInt(time.Now().UnixNano(), 10))
	if err := os.Rename(w.dir, archive); err != nil {
		return "", errors.New("旧版安装目录仍被占用，请先退出 YouYu 后重试")
	}
	return archive, nil
}

func restoreLegacy(archive, destination string) error {
	if archive == "" {
		return nil
	}
	if _, err := os.Lstat(destination); err == nil {
		failed := destination + ".failed-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(destination, failed); err != nil {
			return errors.New("新版安装失败，旧版目录无法恢复")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(archive, destination); err != nil {
		return errors.New("新版安装失败，旧版目录无法恢复")
	}
	return nil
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
			text := "未能完成安装。\n\n" + err.Error()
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
	if !automatic {
		plan.BeforeInspect = func() (func() error, error) {
			if err := w.idle(); err != nil {
				return nil, err
			}
			legacyArchive, err := w.moveLegacyAside()
			if err != nil || legacyArchive == "" {
				return nil, err
			}
			return func() error { return restoreLegacy(legacyArchive, w.dir) }, nil
		}
	}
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
