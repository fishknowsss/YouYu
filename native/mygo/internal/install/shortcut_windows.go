package install

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	createInstance   = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	propVariantClear = windows.NewLazySystemDLL("ole32.dll").NewProc("PropVariantClear")
	parseDisplayName = windows.NewLazySystemDLL("shell32.dll").NewProc("SHParseDisplayName")
	shChangeNotify   = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")
)

type propertyKey struct {
	fmtid windows.GUID
	pid   uint32
}

// PROPVARIANT on windows/amd64 (24 bytes): vt=31 (VT_LPWSTR) holds a UTF-16 pointer in val.
type propVariant struct {
	vt        uint16
	reserved1 uint16
	reserved2 uint16
	reserved3 uint16
	val       uintptr
	pad       uintptr
}

const vtLPWSTR = 31

func appUserModelPropertyKey() propertyKey {
	// PKEY_AppUserModel_ID: {9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}, 5
	fmtid, _ := windows.GUIDFromString("{9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3}")
	return propertyKey{fmtid: fmtid, pid: 5}
}

func setShortcutAppUserModelID(link *comObject, appID string) {
	if link == nil || appID == "" {
		return
	}
	iidStore, _ := windows.GUIDFromString("{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}")
	var store *comObject
	hr, _, _ := syscall.SyscallN(link.methods[0], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&iidStore)), uintptr(unsafe.Pointer(&store)))
	if int32(hr) < 0 || store == nil {
		return
	}
	defer store.release()
	appIDW, err := windows.UTF16PtrFromString(appID)
	if err != nil {
		return
	}
	key := appUserModelPropertyKey()
	pv := propVariant{vt: vtLPWSTR, val: uintptr(unsafe.Pointer(appIDW))}
	// IPropertyStore vtable: 5=GetValue, 6=SetValue, 7=Commit.
	hr, _, _ = syscall.SyscallN(store.methods[6], uintptr(unsafe.Pointer(store)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&pv)))
	if int32(hr) >= 0 {
		_, _, _ = syscall.SyscallN(store.methods[7], uintptr(unsafe.Pointer(store)))
	}
	runtime.KeepAlive(appIDW)
}

func notifyShellIconRefresh() {
	// SHCNE_ASSOCCHANGED (0x08000000), SHCNF_IDLIST (0x0000) flushes Explorer/Start Menu icon cache.
	_, _, _ = shChangeNotify.Call(0x08000000, 0x0000, 0, 0)
}

// Shell links can expand an 8.3 parent (e.g. a short TEMP path). Only
// canonicalize the known local installation directory, never a link's
// untrusted destination. The executable can already be gone during rollback.
func (w windowsLocation) ownsShortcut(target string) bool {
	if strings.EqualFold(target, w.exe()) {
		return true
	}
	dir, err := windows.UTF16PtrFromString(w.dir)
	if err != nil {
		return false
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetLongPathName(dir, &buf[0], uint32(len(buf)))
	return err == nil && n > 0 && n < uint32(len(buf)) &&
		strings.EqualFold(target, filepath.Join(windows.UTF16ToString(buf[:n]), "YouYu.exe"))
}

// IShellLinkW + IPersistFile. Use the shell's Unicode shortcut implementation,
// without launching a script interpreter or asking for machine-wide access.
type comObject struct{ methods *[21]uintptr }

func (obj *comObject) release() {
	syscall.SyscallN(obj.methods[2], uintptr(unsafe.Pointer(obj)))
}

func shortcut(path, exe string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && !errors.Is(err, syscall.Errno(1)) {
		return "", err
	}
	defer windows.CoUninitialize()

	clsid, _ := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")
	iid, _ := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}")
	persist, _ := windows.GUIDFromString("{0000010B-0000-0000-C000-000000000046}")
	var link, file *comObject
	fail := errors.New("无法访问开始菜单快捷方式")
	hr, _, _ := createInstance.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&link)))
	if int32(hr) < 0 || link == nil {
		return "", fail
	}
	defer link.release()
	hr, _, _ = syscall.SyscallN(link.methods[0], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&persist)), uintptr(unsafe.Pointer(&file)))
	if int32(hr) < 0 || file == nil {
		return "", fail
	}
	defer file.release()
	pathW, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	if exe == "" {
		hr, _, _ = syscall.SyscallN(file.methods[5], uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(pathW)), 0)
		if int32(hr) < 0 {
			return "", fail
		}
		buf := make([]uint16, 32768)
		// GetPath with no flags returns the expanded target. SLGP_RAWPATH
		// can preserve environment variables instead of a filesystem path.
		hr, _, _ = syscall.SyscallN(link.methods[3], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
		if int32(hr) < 0 {
			return "", fail
		}
		return windows.UTF16ToString(buf), nil
	}
	exeW, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return "", err
	}
	// Point WorkingDirectory to the parent of the install dir (e.g. %LOCALAPPDATA%\Programs)
	// so shortcut-launched YouYu.exe and its WebView2/Mihomo descendants never lock Programs\YouYu.
	dirW, err := windows.UTF16PtrFromString(parentWorkDirForExe(exe))
	if err != nil {
		return "", err
	}
	descW, err := windows.UTF16PtrFromString("YouYu")
	if err != nil {
		return "", err
	}
	// IShellLinkW vtable: 7=SetDescription, 8=GetWorkingDirectory, 9=SetWorkingDirectory, 17=SetIconLocation, 20=SetPath.
	// SetPath can interpret a literal %NAME% in a directory as an environment
	// variable. Bind the existing file by its shell item ID in that case.
	if strings.Count(exe, "%") >= 2 {
		var item unsafe.Pointer
		hr, _, _ = parseDisplayName.Call(uintptr(unsafe.Pointer(exeW)), 0, uintptr(unsafe.Pointer(&item)), 0, 0)
		if int32(hr) < 0 || item == nil {
			return "", fail
		}
		defer windows.CoTaskMemFree(item)
		hr, _, _ = syscall.SyscallN(link.methods[5], uintptr(unsafe.Pointer(link)), uintptr(item))
	} else {
		hr, _, _ = syscall.SyscallN(link.methods[20], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(exeW)))
	}
	if int32(hr) < 0 {
		return "", fail
	}
	_, _, _ = syscall.SyscallN(link.methods[9], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(dirW)))
	_, _, _ = syscall.SyscallN(link.methods[17], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(exeW)), 0)
	_, _, _ = syscall.SyscallN(link.methods[7], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(descW)))
	setShortcutAppUserModelID(link, LoginValue)
	hr, _, _ = syscall.SyscallN(file.methods[6], uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(pathW)), 1)
	if int32(hr) < 0 {
		return "", fail
	}
	return exe, nil
}

func shortcutAppUserModelID(path string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && !errors.Is(err, syscall.Errno(1)) {
		return "", err
	}
	defer windows.CoUninitialize()

	clsid, _ := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")
	iid, _ := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}")
	persist, _ := windows.GUIDFromString("{0000010B-0000-0000-C000-000000000046}")
	iidStore, _ := windows.GUIDFromString("{886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99}")
	var link, file, store *comObject
	fail := errors.New("无法访问开始菜单快捷方式")
	hr, _, _ := createInstance.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&link)))
	if int32(hr) < 0 || link == nil {
		return "", fail
	}
	defer link.release()
	hr, _, _ = syscall.SyscallN(link.methods[0], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&persist)), uintptr(unsafe.Pointer(&file)))
	if int32(hr) < 0 || file == nil {
		return "", fail
	}
	defer file.release()
	pathW, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	hr, _, _ = syscall.SyscallN(file.methods[5], uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(pathW)), 0)
	if int32(hr) < 0 {
		return "", fail
	}
	hr, _, _ = syscall.SyscallN(link.methods[0], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&iidStore)), uintptr(unsafe.Pointer(&store)))
	if int32(hr) < 0 || store == nil {
		return "", fail
	}
	defer store.release()
	key := appUserModelPropertyKey()
	var pv propVariant
	hr, _, _ = syscall.SyscallN(store.methods[5], uintptr(unsafe.Pointer(store)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&pv)))
	if int32(hr) < 0 {
		return "", fail
	}
	defer func() {
		if propVariantClear.Find() == nil {
			_, _, _ = propVariantClear.Call(uintptr(unsafe.Pointer(&pv)))
		}
	}()
	if pv.vt != vtLPWSTR || pv.val == 0 {
		return "", nil
	}
	return windows.UTF16PtrToString((*uint16)(nativeAddr(pv.val))), nil
}

func nativeAddr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func shortcutWorkingDir(path string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && !errors.Is(err, syscall.Errno(1)) {
		return "", err
	}
	defer windows.CoUninitialize()

	clsid, _ := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")
	iid, _ := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}")
	persist, _ := windows.GUIDFromString("{0000010B-0000-0000-C000-000000000046}")
	var link, file *comObject
	fail := errors.New("无法访问开始菜单快捷方式")
	hr, _, _ := createInstance.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&link)))
	if int32(hr) < 0 || link == nil {
		return "", fail
	}
	defer link.release()
	hr, _, _ = syscall.SyscallN(link.methods[0], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&persist)), uintptr(unsafe.Pointer(&file)))
	if int32(hr) < 0 || file == nil {
		return "", fail
	}
	defer file.release()
	pathW, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	hr, _, _ = syscall.SyscallN(file.methods[5], uintptr(unsafe.Pointer(file)), uintptr(unsafe.Pointer(pathW)), 0)
	if int32(hr) < 0 {
		return "", fail
	}
	buf := make([]uint16, 32768)
	hr, _, _ = syscall.SyscallN(link.methods[8], uintptr(unsafe.Pointer(link)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if int32(hr) < 0 {
		return "", fail
	}
	return windows.UTF16ToString(buf), nil
}
