package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\YouYu.Desktop.2`
const UninstallArgument = "--uninstall"

// LoginValue is the application identifier passed to MyGo in windows.mjs.
const LoginValue = "studio.youyu.proxy"

type windowsLocation struct {
	dir         string
	link        string
	key         string
	legacyLink  string
	desktopLink string
	wantDesktop bool
}

func location() (windowsLocation, error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return windowsLocation{}, err
	}
	programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0)
	if err != nil {
		return windowsLocation{}, err
	}
	desktop, _ := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	var desktopLink string
	if desktop != "" {
		desktopLink = filepath.Join(desktop, "YouYu.lnk")
	}
	return windowsLocation{
		dir:         filepath.Join(base, "Programs", "YouYu"),
		link:        filepath.Join(programs, "YouYu.lnk"),
		key:         uninstallKey,
		legacyLink:  filepath.Join(programs, "YouYu 2.lnk"),
		desktopLink: desktopLink,
	}, nil
}

func (w windowsLocation) exe() string { return filepath.Join(w.dir, "YouYu.exe") }

func samePath(a, b string) bool {
	if strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) {
		return true
	}
	fa, ea := os.Stat(a)
	fb, eb := os.Stat(b)
	return ea == nil && eb == nil && os.SameFile(fa, fb)
}

func (w windowsLocation) ownsRegistration() (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, w.key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer k.Close()
	path, _, err := k.GetStringValue("InstallLocation")
	if err != nil || !samePath(path, w.dir) {
		return false, errors.New("卸载记录属于其他安装位置")
	}
	return true, nil
}

func (w windowsLocation) removeOwnedShortcut(path string) {
	if path == "" {
		return
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	if target, err := shortcut(path, ""); err == nil && w.ownsShortcut(target) {
		_ = os.Remove(path)
	}
}

func dirSizeKB(dir string) uint32 {
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	if total <= 0 {
		return 0
	}
	return uint32((total + 1023) / 1024)
}

func (w windowsLocation) register(version string) error {
	exists, err := w.ownsRegistration()
	if err != nil {
		return err
	}
	linked := false
	if info, e := os.Lstat(w.link); e == nil {
		if !info.Mode().IsRegular() {
			return errors.New("开始菜单中已有同名项目")
		}
		path, e := shortcut(w.link, "")
		canReplaceLegacy := version != "" && e == nil && strings.EqualFold(filepath.Base(path), "YouYu.exe")
		if e != nil || (!w.ownsShortcut(path) && !canReplaceLegacy) {
			return errors.New("请保留或重命名开始菜单中的同名快捷方式")
		}
		linked = true
	} else if !os.IsNotExist(e) {
		return e
	}
	if version == "" {
		if linked {
			if err = os.Remove(w.link); err != nil {
				return err
			}
		}
		w.removeOwnedShortcut(w.legacyLink)
		w.removeOwnedShortcut(w.desktopLink)
		if exists {
			if err = registry.DeleteKey(registry.CURRENT_USER, w.key); err != nil {
				return err
			}
		}
		notifyShellIconRefresh()
		return nil
	}
	if _, err = shortcut(w.link, w.exe()); err != nil {
		return err
	}
	w.removeOwnedShortcut(w.legacyLink)
	if w.desktopLink != "" {
		if info, e := os.Lstat(w.desktopLink); e == nil && info.Mode().IsRegular() {
			if target, e := shortcut(w.desktopLink, ""); e == nil && w.ownsShortcut(target) {
				_, _ = shortcut(w.desktopLink, w.exe())
			}
		} else if os.IsNotExist(e) && w.wantDesktop {
			_, _ = shortcut(w.desktopLink, w.exe())
		}
	}
	return w.writeRegistration(version, false)
}

func (w windowsLocation) writeRegistration(version string, restore bool) error {
	k, existed, err := registry.CreateKey(registry.CURRENT_USER, w.key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if restore && existed {
		return errors.New("卸载登记已发生变化，已保留新登记")
	}
	if err = k.SetStringValue("InstallLocation", w.dir); err != nil {
		return err
	}
	for name, value := range map[string]string{
		"DisplayName":     "YouYu",
		"Publisher":       "YouYu",
		"DisplayVersion":  version,
		"DisplayIcon":     w.exe() + ",0",
		"UninstallString": `"` + w.exe() + `" ` + UninstallArgument,
		"InstallDate":     time.Now().Format("20060102"),
		"URLInfoAbout":    "https://youyu.fishknowsss.com/",
	} {
		if err = k.SetStringValue(name, value); err != nil {
			return err
		}
	}
	if kb := dirSizeKB(w.dir); kb > 0 {
		_ = k.SetDWordValue("EstimatedSize", kb)
	}
	err = errors.Join(k.SetDWordValue("NoModify", 1), k.SetDWordValue("NoRepair", 1))
	notifyShellIconRefresh()
	return err
}

func IsInstalled() bool {
	w, err := location()
	if err != nil {
		return false
	}
	exe, err := os.Executable()
	return err == nil && samePath(w.exe(), exe)
}

func message(text string, kind uint32) bool {
	title, _ := windows.UTF16PtrFromString("YouYu")
	msg, _ := windows.UTF16PtrFromString(text)
	id, _ := windows.MessageBox(0, msg, title, kind)
	return id == 6 // IDYES
}
