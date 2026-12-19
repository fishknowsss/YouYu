package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func showStartupError(text string) {
	title, _ := windows.UTF16PtrFromString("YouYu")
	message, _ := windows.UTF16PtrFromString(text)
	_, _ = windows.MessageBox(0, message, title, windows.MB_OK|windows.MB_ICONERROR)
}

// 1.x preferred a per-user scheduled task and fell back to a Run value
// with the same identifier. Never remove, launch or replace an old entry.
const oldLoginMessage = "旧版 YouYu 仍会在登录时启动。请先在旧版关闭开机启动。"
const unknownLoginMessage = "无法确认登录项归属，已保留原设置。"

func loginConflict(enable bool) string {
	if enable && hasLegacyLoginTask() {
		return oldLoginMessage
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return ""
	}
	if err != nil {
		return unknownLoginMessage
	}
	defer key.Close()
	value, _, err := key.GetStringValue(install.LoginValue)
	if errors.Is(err, registry.ErrNotExist) {
		return ""
	}
	if err != nil {
		return unknownLoginMessage
	}
	exe, err := os.Executable()
	if err != nil {
		return unknownLoginMessage
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return loginOwnerConflict(value, exe)
}

func loginOwnerConflict(value, exe string) string {
	if strings.EqualFold(value, `"`+exe+`" --mygo-opened-at-login`) {
		return ""
	}
	args, err := windows.DecomposeCommandLine(value)
	if err == nil && len(args) == 2 && strings.EqualFold(filepath.Base(args[0]), "YouYu.exe") && backgroundRequest(args[1:]) {
		return oldLoginMessage
	}
	return unknownLoginMessage
}

// Probe only these two names on explicit enable, never enumerate tasks or
// run a shell on the startup, menu refresh or connection paths.
func hasLegacyLoginTask() bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return false
	}
	sid := user.User.Sid.String()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, name := range legacyLoginTaskNames(sid) {
		cmd := exec.CommandContext(ctx, filepath.Join(dir, "schtasks.exe"), "/Query", "/TN", name, "/XML")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		data, err := cmd.Output()
		if err == nil && legacyLoginTask(data, sid) {
			return true
		}
	}
	return false
}

func legacyLoginTaskNames(sid string) []string {
	return []string{"YouYu-Startup-" + sid, "YouYu"}
}

// Disable removes only the old YouYu startup entries that we can positively
// identify. This is intentionally separate from refresh and enable, so a
// normal tray-menu redraw never touches another program's login settings.
func disableLegacyLogin() string {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return unknownLoginMessage
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return unknownLoginMessage
	}
	sid := user.User.Sid.String()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, name := range legacyLoginTaskNames(sid) {
		query := exec.CommandContext(ctx, filepath.Join(dir, "schtasks.exe"), "/Query", "/TN", name, "/XML")
		query.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		data, queryErr := query.Output()
		if queryErr != nil || !legacyLoginTask(data, sid) {
			continue
		}
		remove := exec.CommandContext(ctx, filepath.Join(dir, "schtasks.exe"), "/Delete", "/TN", name, "/F")
		remove.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := remove.Run(); err != nil {
			return "无法关闭旧版 YouYu 的开机启动，请在任务计划程序中停用对应的 YouYu 任务。"
		}
	}
	if err := disableLegacyRunValues(); err != nil {
		return err.Error()
	}
	return ""
}

func disableLegacyRunValues() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("无法关闭旧版 YouYu 的开机启动，请在系统设置的登录应用中停用它。")
	}
	defer key.Close()
	exe, err := os.Executable()
	if err != nil {
		return errors.New("无法确认 YouYu 的开机启动来源。")
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	for _, name := range []string{install.LoginValue, "YouYu"} {
		value, _, e := key.GetStringValue(name)
		if e != nil {
			continue
		}
		if loginOwnerConflict(value, exe) != oldLoginMessage {
			continue
		}
		if e = key.DeleteValue(name); e != nil && !errors.Is(e, registry.ErrNotExist) {
			return errors.New("无法关闭旧版 YouYu 的开机启动，请在系统设置的登录应用中停用它。")
		}
	}
	return nil
}

func legacyLoginTask(data []byte, sid string) bool {
	// schtasks emits UTF-16LE, with or without a byte order mark.
	if len(data) > 1 && (data[1] == 0 || bytes.HasPrefix(data, []byte{0xff, 0xfe})) {
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		data = []byte(windows.UTF16ToString(units))
	}
	start := bytes.Index(data, []byte("<Task"))
	if start < 0 {
		return false
	}
	var task struct {
		Owner   string `xml:"Principals>Principal>UserId"`
		Enabled *bool  `xml:"Settings>Enabled"`
		Logon   *struct {
			Enabled *bool  `xml:"Enabled"`
			User    string `xml:"UserId"`
		} `xml:"Triggers>LogonTrigger"`
		Command   string `xml:"Actions>Exec>Command"`
		Arguments string `xml:"Actions>Exec>Arguments"`
	}
	if xml.Unmarshal(data[start:], &task) != nil || task.Logon == nil ||
		task.Enabled != nil && !*task.Enabled || task.Logon.Enabled != nil && !*task.Logon.Enabled ||
		!strings.EqualFold(strings.TrimSpace(task.Owner), sid) || task.Logon.User != "" && !strings.EqualFold(strings.TrimSpace(task.Logon.User), sid) {
		return false
	}
	path := strings.Trim(strings.TrimSpace(task.Command), `"`)
	return strings.EqualFold(filepath.Base(path), "YouYu.exe") && backgroundRequest([]string{strings.TrimSpace(task.Arguments)})
}
