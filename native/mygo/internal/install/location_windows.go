package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\YouYu.Desktop.2`
const UninstallArgument = "--uninstall"

// LoginValue is the application identifier passed to MyGo in windows.mjs.
const LoginValue = "studio.youyu.proxy"

type windowsLocation struct {
	dir  string
	link string
	key  string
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
	return windowsLocation{filepath.Join(base, "Programs", "YouYu"), filepath.Join(programs, "YouYu 2.lnk"), uninstallKey}, nil
}
func (w windowsLocation) exe() string { return filepath.Join(w.dir, "YouYu.exe") }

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
	if err != nil || !strings.EqualFold(filepath.Clean(path), w.dir) {
		return false, errors.New("卸载记录属于其他安装位置")
	}
	return true, nil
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
		if e != nil || !strings.EqualFold(path, w.exe()) {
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
		if exists {
			return registry.DeleteKey(registry.CURRENT_USER, w.key)
		}
		return nil
	}
	if !linked {
		if _, err = shortcut(w.link, w.exe()); err != nil {
			return err
		}
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, w.key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err = k.SetStringValue("InstallLocation", w.dir); err != nil {
		return err
	}
	for name, value := range map[string]string{
		"DisplayName": "YouYu", "Publisher": "YouYu", "DisplayVersion": version,
		"DisplayIcon": w.exe() + ",0", "UninstallString": `"` + w.exe() + `" ` + UninstallArgument,
	} {
		if err = k.SetStringValue(name, value); err != nil {
			return err
		}
	}
	return errors.Join(k.SetDWordValue("NoModify", 1), k.SetDWordValue("NoRepair", 1))
}

func IsInstalled() bool {
	w, err := location()
	if err != nil {
		return false
	}
	exe, err := os.Executable()
	return err == nil && strings.EqualFold(w.exe(), exe)
}

func message(text string, kind uint32) bool {
	title, _ := windows.UTF16PtrFromString("YouYu")
	msg, _ := windows.UTF16PtrFromString(text)
	id, _ := windows.MessageBox(0, msg, title, kind)
	return id == 6 // IDYES
}
