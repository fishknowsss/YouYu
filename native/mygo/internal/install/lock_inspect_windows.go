//go:build windows

package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	rstrtmgrDLL        = windows.NewLazySystemDLL("rstrtmgr.dll")
	procRmStartSession = rstrtmgrDLL.NewProc("RmStartSession")
	procRmRegisterRes  = rstrtmgrDLL.NewProc("RmRegisterResources")
	procRmGetList      = rstrtmgrDLL.NewProc("RmGetList")
	procRmEndSession   = rstrtmgrDLL.NewProc("RmEndSession")
)

type rmUniqueProcess struct {
	PID       uint32
	StartTime windows.Filetime
}

type rmProcessInfo struct {
	Process          rmUniqueProcess
	AppName          [256]uint16
	ServiceShortName [64]uint16
	ApplicationType  uint32
	AppStatus        uint32
	TSSessionID      uint32
	Restartable      int32
}

func describeDirLockError(dir, fallback string) error {
	return errors.New(describeDirLockErrorMessage(fallback, findLockingProcesses(dir)))
}

func findLockingProcesses(dir string) []string {
	self := windows.GetCurrentProcessId()
	var names []string

	// 1. Check live same-session processes whose executable sits inside dir.
	for _, p := range findProcessesInDir(dir, self) {
		names = append(names, p.name)
		if p.handle != 0 {
			_ = windows.CloseHandle(p.handle)
		}
	}

	// 2. Query Windows Restart Manager (read-only) for open handles on key files.
	files := collectLockCandidateFiles(dir, 24)
	if len(files) > 0 {
		names = append(names, queryRestartManager(files, self)...)
	}
	return names
}

func collectLockCandidateFiles(dir string, limit int) []string {
	if dir == "" || limit <= 0 {
		return nil
	}
	var out []string
	seen := make(map[string]bool, limit)
	addIfRegular := func(path string) {
		if len(out) >= limit {
			return
		}
		key := strings.ToLower(path)
		if seen[key] {
			return
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || isReparsePoint(path, info) {
			return
		}
		seen[key] = true
		out = append(out, path)
	}

	// Prioritize primary binaries first.
	addIfRegular(filepath.Join(dir, "YouYu.exe"))
	addIfRegular(filepath.Join(dir, "resources", "mihomo.exe"))

	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= limit {
			return nil
		}
		info, lerr := os.Lstat(path)
		if lerr != nil || isReparsePoint(path, info) {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext == ".exe" || ext == ".dll" || ext == ".json" {
			addIfRegular(path)
		}
		return nil
	})
	return out
}

func queryRestartManager(files []string, selfPID uint32) []string {
	if len(files) == 0 || procRmStartSession.Find() != nil {
		return nil
	}
	var session uint32
	var sessionKey [64]uint16
	r, _, _ := procRmStartSession.Call(
		uintptr(unsafe.Pointer(&session)),
		0,
		uintptr(unsafe.Pointer(&sessionKey[0])),
	)
	if r != 0 {
		return nil
	}
	defer func() {
		_, _, _ = procRmEndSession.Call(uintptr(session))
	}()

	ptrs := make([]*uint16, 0, len(files))
	for _, f := range files {
		p, err := windows.UTF16PtrFromString(f)
		if err == nil {
			ptrs = append(ptrs, p)
		}
	}
	if len(ptrs) == 0 {
		return nil
	}
	r, _, _ = procRmRegisterRes.Call(
		uintptr(session),
		uintptr(len(ptrs)),
		uintptr(unsafe.Pointer(&ptrs[0])),
		0, 0, 0, 0,
	)
	if r != 0 {
		return nil
	}

	var needed, count, reasons uint32
	r, _, _ = procRmGetList.Call(
		uintptr(session),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&count)),
		0,
		uintptr(unsafe.Pointer(&reasons)),
	)
	if r != uintptr(windows.ERROR_MORE_DATA) || needed == 0 {
		return nil
	}
	if needed > 64 {
		needed = 64
	}
	infos := make([]rmProcessInfo, needed)
	count = needed
	r, _, _ = procRmGetList.Call(
		uintptr(session),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&count)),
		uintptr(unsafe.Pointer(&infos[0])),
		uintptr(unsafe.Pointer(&reasons)),
	)
	if r != 0 && r != uintptr(windows.ERROR_MORE_DATA) {
		return nil
	}
	if int(count) > len(infos) {
		count = uint32(len(infos))
	}
	out := make([]string, 0, count)
	for _, info := range infos[:count] {
		if info.Process.PID == 0 || info.Process.PID == selfPID {
			continue
		}
		if h, imgPath, err := processHandle(info.Process.PID); err == nil {
			_ = windows.CloseHandle(h)
			if base := filepath.Base(imgPath); base != "" {
				out = append(out, base)
				continue
			}
		}
		if appName := strings.TrimSpace(windows.UTF16ToString(info.AppName[:])); appName != "" {
			out = append(out, appName)
		}
	}
	return out
}
