package main

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const codexFamily = "OpenAI.Codex_2p2nqsd0c76g0"

var (
	codexKernel        = windows.NewLazySystemDLL("kernel32.dll")
	codexPackages      = codexKernel.NewProc("FindPackagesByPackageFamily")
	codexPackagePath   = codexKernel.NewProc("GetPackagePathByFullName")
	codexProcessFamily = codexKernel.NewProc("GetPackageFamilyName")
)

func prepareCodexLaunch(ctx context.Context) (func(string) error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var token windows.Token
	var elevated, n uint32
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE, &token); err != nil {
		return nil, errors.New("未能确认当前用户身份")
	}
	defer token.Close()
	if err := windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &n); err != nil || n != 4 || elevated != 0 {
		return nil, errors.New("请用普通用户权限运行 YouYu 后再打开 Codex")
	}
	exe, err := codexDesktop()
	if err != nil {
		return nil, err
	}
	env, err := token.Environ(false)
	if err != nil {
		return nil, errors.New("无法读取当前用户环境")
	}
	return func(proxyURL string) error {
		current, err := codexDesktop()
		if err != nil {
			return err
		}
		if current != exe {
			return errCodexMissing
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		cmd := codexCommand(exe, env, proxyURL)
		if err := cmd.Start(); err != nil {
			return errors.New("Windows 未能启动 Codex，请检查桌面端是否可用")
		}
		return cmd.Process.Release()
	}, nil
}

func codexCommand(exe string, env []string, proxyURL string) *exec.Cmd {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{NoInheritHandles: true}
	for _, pair := range env {
		key, _, _ := strings.Cut(pair, "=")
		key = strings.ToUpper(key)
		if !strings.HasPrefix(key, "YOUYU_") && key != "ELECTRON_RUN_AS_NODE" && key != "NODE_OPTIONS" {
			cmd.Env = append(cmd.Env, pair)
		}
	}
	// os/exec keeps the last value for each case-insensitive Windows key.
	for _, pair := range codexProxyEnv(proxyURL) {
		key, _, _ := strings.Cut(pair, "=")
		if strings.ToUpper(key) == key {
			cmd.Env = append(cmd.Env, pair)
		}
	}
	return cmd
}

// Only the registered full-trust desktop entry can receive a child environment.
// Shell activation by AUMID cannot pass one and may reuse an existing process.
func codexDesktop() (string, error) {
	const packageFilterHead, developmentMode = 0x10, 0x10000
	family, _ := windows.UTF16PtrFromString(codexFamily)
	var full [128]uint16
	var name *uint16
	var props uint32
	count, size := uint32(1), uint32(len(full))
	rc, _, _ := codexPackages.Call(uintptr(unsafe.Pointer(family)), packageFilterHead, uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&name)), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&full[0])), uintptr(unsafe.Pointer(&props)))
	if rc != 0 || count != 1 || name != &full[0] || props&developmentMode != 0 {
		return "", errCodexMissing
	}
	var path [32768]uint16
	size = uint32(len(path))
	rc, _, _ = codexPackagePath.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&path[0])))
	dir := windows.UTF16ToString(path[:])
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if rc != 0 || err != nil || !codexPackageDir(dir, programs, windows.UTF16ToString(full[:])) {
		return "", errCodexMissing
	}
	m, err := os.Open(filepath.Join(dir, "AppxManifest.xml"))
	if err != nil {
		return "", errCodexMissing
	}
	defer m.Close()
	entry := codexEntry(m)
	if entry == "" {
		return "", errCodexMissing
	}
	exe := filepath.Join(dir, entry)
	f, err := os.Open(exe)
	if err != nil {
		return "", errCodexMissing
	}
	defer f.Close()
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &path[0], uint32(len(path)), 0)
	if err != nil || n >= uint32(len(path)) || !strings.EqualFold(windows.UTF16ToString(path[:n]), `\\?\`+exe) {
		return "", errCodexMissing
	}
	return exe, codexIdle(exe)
}

func codexPackageDir(dir, programs, name string) bool {
	volume := filepath.VolumeName(dir)
	if len(volume) != 2 || !filepath.IsAbs(dir) || !strings.EqualFold(filepath.Base(dir), name) {
		return false
	}
	root := filepath.Dir(dir)
	return strings.EqualFold(root, filepath.Join(programs, "WindowsApps")) || strings.EqualFold(root, volume+`\WindowsApps`)
}

func codexEntry(r io.Reader) string {
	var manifest struct {
		Apps []struct {
			ID         string `xml:"Id,attr"`
			Entry      string `xml:"EntryPoint,attr"`
			Runtime    string `xml:"RuntimeBehavior,attr"`
			Trust      string `xml:"TrustLevel,attr"`
			Executable string `xml:"Executable,attr"`
		} `xml:"Applications>Application"`
	}
	if xml.NewDecoder(io.LimitReader(r, 1<<20)).Decode(&manifest) != nil {
		return ""
	}
	for _, app := range manifest.Apps {
		desktop := strings.EqualFold(app.Entry, "Windows.FullTrustApplication") ||
			(app.Entry == "" && app.Trust == "mediumIL" && (app.Runtime == "packagedClassicApp" || app.Runtime == "win32App"))
		if app.ID == "App" && desktop && (app.Trust == "" || app.Trust == "mediumIL") {
			switch strings.ToLower(app.Executable) {
			case `app\codex.exe`, `app\chatgpt.exe`, `app\codex-desktop.exe`:
				return app.Executable
			}
		}
	}
	return ""
}

func codexIdle(exe string) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var session uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session); err != nil {
		return err
	}
	var row windows.ProcessEntry32
	row.Size = uint32(unsafe.Sizeof(row))
	for err = windows.Process32First(snap, &row); err == nil; err = windows.Process32Next(snap, &row) {
		switch strings.ToLower(windows.UTF16ToString(row.ExeFile[:])) {
		case "codex.exe", "chatgpt.exe", "codex-desktop.exe":
		default:
			continue
		}
		var other uint32
		if windows.ProcessIdToSessionId(row.ProcessID, &other) != nil {
			return errCodexRunning
		}
		if other != session {
			continue
		}
		h, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, row.ProcessID)
		if openErr != nil {
			return errCodexRunning
		}
		inUse := isCodexDesktop(h, exe)
		windows.CloseHandle(h)
		if inUse {
			return errCodexRunning
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	return nil
}

func isCodexDesktop(h windows.Handle, exe string) bool {
	var family [128]uint16
	n := uint32(len(family))
	rc, _, _ := codexProcessFamily.Call(uintptr(h), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&family[0])))
	if rc == 0 {
		return windows.UTF16ToString(family[:]) == codexFamily
	}
	var path [32768]uint16
	n = uint32(len(path))
	return rc != uintptr(windows.APPMODEL_ERROR_NO_PACKAGE) || windows.QueryFullProcessImageName(h, 0, &path[0], &n) != nil ||
		strings.EqualFold(windows.UTF16ToString(path[:n]), exe)
}
