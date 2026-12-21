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
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func Uninstall() error {
	w, err := location()
	if err != nil || !IsInstalled() {
		return errors.New("请从系统设置卸载已安装的 YouYu")
	}
	if !message("卸载 YouYu？\n\n保留订阅、设置和本机数据。", windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_DEFBUTTON2) {
		return nil
	}
	if err = os.Chdir(filepath.Dir(w.dir)); err != nil {
		return err
	}
	if err = w.remove(); err != nil {
		return err
	}
	const run = `Software\Microsoft\Windows\CurrentVersion\Run`
	const id = LoginValue
	k, e := registry.OpenKey(registry.CURRENT_USER, run, registry.QUERY_VALUE|registry.SET_VALUE)
	if e == nil {
		defer k.Close()
		if value, _, e := k.GetStringValue(id); e == nil && strings.EqualFold(value, `"`+w.exe()+`" --mygo-opened-at-login`) {
			return k.DeleteValue(id)
		}
	}
	return nil
}

func (w windowsLocation) remove() error {
	unlock, err := lock(filepath.Dir(w.dir))
	if err != nil {
		return err
	}
	defer unlock()
	if err = w.idle(); err != nil {
		return err
	}
	if ok, e := w.ownsRegistration(); e != nil || !ok {
		return errors.New("未找到本机安装记录")
	}
	installed, err := inspectIfPresent(w.dir, bundle.Windows)
	if err != nil || installed == nil {
		return errors.New("安装目录不完整或无效，已保留原件")
	}
	parent := filepath.Dir(w.dir)
	stage, err := os.MkdirTemp(parent, ".youyu-uninstall-")
	if err != nil {
		return err
	}
	defer os.Remove(stage)
	image := filepath.Join(stage, "YouYu.exe")
	pending, err := prepareCleanup(image)
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("等待 Windows PowerShell 启动超时，已保留应用。请稍后再卸载")
	}
	if err != nil {
		return errors.New("无法启动卸载程序，已保留应用")
	}
	if err = w.register(""); err != nil {
		pending.Abort()
		return err
	}
	if err = renamePath(w.exe(), image); err != nil {
		pending.Abort()
		return errors.Join(err, w.register(installed.Version))
	}
	retired := filepath.Join(stage, "files")
	if err = renamePath(w.dir, retired); err != nil {
		pending.Abort()
		return errors.Join(err, renamePath(image, w.exe()), w.register(installed.Version))
	}
	if err = pending.Commit(); err != nil {
		return errors.Join(err, renamePath(retired, w.dir), renamePath(image, w.exe()), w.register(installed.Version))
	}
	return os.RemoveAll(retired)
}

// An executing image remains locked until the uninstaller exits. This single
// Windows PowerShell 5.1 process holds the parent process handle, then removes
// that one file and its now-empty temporary directory. No recursive removal,
// shell interpolation, elevation, or persisted background task.
const cleanupCommand = `$ErrorActionPreference = 'Stop'
$owner = [Diagnostics.Process]::GetProcessById([int]$env:YOUYU_UNINSTALL_PID)
$handle = $owner.Handle
$image = [IO.Path]::GetFullPath($env:YOUYU_UNINSTALL_FILE)
$folder = [IO.Path]::GetDirectoryName($image)
if ([IO.Path]::GetFileName($image) -cne 'YouYu.exe' -or [IO.Path]::GetFileName($folder) -cnotmatch '^\.youyu-uninstall-[0-9]+$') { exit 1 }
[Console]::Out.WriteLine('ready')
if ([Console]::In.ReadLine() -cne 'apply') { exit 0 }
if (!$owner.WaitForExit(15000)) { exit 1 }
[IO.File]::Delete($image)
[IO.Directory]::Delete($folder)
`

func cleanupProcess(script string, image string) (*exec.Cmd, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ps := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-NoLogo", "-Command", script)
	cmd.Dir = system
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		switch strings.ToLower(key) {
		case "psmodulepath", "psmoduleanalysiscachepath", "youyu_uninstall_pid", "youyu_uninstall_file":
			continue
		}
		cmd.Env = append(cmd.Env, v)
	}
	cmd.Env = append(cmd.Env, "YOUYU_UNINSTALL_PID="+strconv.Itoa(os.Getpid()), "YOUYU_UNINSTALL_FILE="+image)
	return cmd, nil
}
func prepareCleanup(image string) (*Pending, error) {
	cmd, err := cleanupProcess(cleanupCommand, image)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Start(ctx, cmd, "ready")
}
