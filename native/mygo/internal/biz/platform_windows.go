package biz

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func openCoreFile(name string) (*os.File, bool, error) {
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, false, err
	}
	return os.NewFile(uintptr(h), name), true, nil
}

// Windows Defender and search indexers can briefly lock a freshly closed temp
// file or target right before MoveFileExW replaces it.
func isRetryableRenameError(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		isRecoveryFileBusy(err) ||
		errors.Is(err, os.ErrPermission)
}

var errLegacyBusy = errors.New("请先在旧版中关闭代理并退出，再启动新版")

// The Windows 1.x single-instance lock is scoped to the user data directory.
// Create only a transient file we own. Never truncate, delete or follow a
// pre-existing lock. Holding a stale file read-only also excludes a new writer.
func lockLegacyProfile(base string) (func(), error) {
	path, err := windows.UTF16PtrFromString(filepath.Join(base, "lockfile"))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if errors.Is(err, windows.ERROR_FILE_EXISTS) || errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		h, err = windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
			windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	}
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return nil, errLegacyBusy
	}
	if err != nil {
		return nil, errors.New("无法访问旧版数据，请检查文件权限")
	}
	return func() { windows.CloseHandle(h) }, nil
}

type windowsPlatformAdapter struct {
	lastUplink          uint64
	proxyKey            string
	restoredFingerprint string
	notify              func() error
	writeProxy          func(registry.Key, string, proxyValue) error
	inet                *winINETOptions
}

func NewDefaultPlatformAdapter(string) PlatformAdapter {
	return &windowsPlatformAdapter{proxyKey: `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, notify: notifyWinINET, writeProxy: writeProxyValue,
		inet: &winINETOptions{policy: unmanagedProxy, read: readAutomaticProxy, set: setAutomaticProxy, verify: verifyActiveProxy}}
}

func (*windowsPlatformAdapter) PlatformName() string { return "win32" }
func (*windowsPlatformAdapter) OSRelease() string {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}

// Only the signed-in Windows user can unwrap this profile's credential key.
// Never replace a stored key on a read or decryption error.
func (*windowsPlatformAdapter) ReadSecretKey(dir string, create bool) ([]byte, error) {
	path := filepath.Join(dir, "device-key.json")
	type keyFile struct {
		Version int    `json:"version"`
		Wrapped []byte `json:"wrapped"`
	}
	data, err := regularFile(path, 8192)
	if create && errors.Is(err, os.ErrNotExist) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		protected, err := cryptData(key, true)
		if err != nil {
			return nil, err
		}
		if err := writeJSONAtomic(path, keyFile{1, protected}); err != nil {
			return nil, err
		}
		return key, nil
	}
	var saved keyFile
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Version != 1 || len(saved.Wrapped) == 0 {
		return nil, errors.New("无法读取设备密钥，已保留原文件")
	}
	key, err := cryptData(saved.Wrapped, false)
	if err != nil || len(key) != 32 {
		return nil, errors.New("请使用原 Windows 账户解锁设备密钥")
	}
	return key, nil
}

func cryptData(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("凭据为空")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	return append([]byte(nil), buf...), nil
}

func (*windowsPlatformAdapter) MihomoEnv() []string {
	env := []string{"GOMEMLIMIT=48MiB", "GOGC=50"}
	for _, k := range []string{"SystemRoot", "WINDIR", "TEMP", "TMP", "USERPROFILE", "LOCALAPPDATA", "TZ"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

func (p *windowsPlatformAdapter) SystemProxyURL(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, p.proxyKey, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return "", errors.New("系统代理未开启")
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil || strings.TrimSpace(server) == "" {
		return "", errors.New("系统代理地址不可用")
	}
	return parseWindowsProxyServer(server)
}

// Assign the suspended child to a non-inheritable job before its first instruction.
// A parent crash then terminates the core and descendants along with the job.
func (*windowsPlatformAdapter) StartChildProcess(cmd *exec.Cmd) (func(), error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	release := func() { _ = windows.CloseHandle(job) }
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		release()
		return nil, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED}
	if err = cmd.Start(); err != nil {
		release()
		return nil, err
	}
	if err = attachAndResume(job, uint32(cmd.Process.Pid)); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		release()
		return nil, fmt.Errorf("无法托管代理内核: %w", err)
	}
	return release, nil
}

func attachAndResume(job windows.Handle, pid uint32) error {
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	if err = windows.AssignProcessToJobObject(job, process); err != nil {
		return err
	}
	// os/exec closes the initial thread handle, so reacquire only this process's thread.
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	var thread windows.ThreadEntry32
	thread.Size = uint32(unsafe.Sizeof(thread))
	for err = windows.Thread32First(snapshot, &thread); err == nil; err = windows.Thread32Next(snapshot, &thread) {
		if thread.OwnerProcessID != pid {
			continue
		}
		h, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, thread.ThreadID)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(h)
		_, err = windows.ResumeThread(h)
		return err
	}
	return err
}

func (*windowsPlatformAdapter) TerminateChildProcess(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func (p *windowsPlatformAdapter) ResolvePhysicalUplink(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	name, _, err := p.defaultUplink()
	if err != nil {
		return "", err
	}
	return ValidatePhysicalInterface(name)
}

func isRecoveryFileBusy(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
