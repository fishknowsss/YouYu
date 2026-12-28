package install

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

func moveInstallation(from, to string) error { return moveUninstallPath(from, to) }

func discardScratch(path string, identity os.FileInfo) {
	h, err := openCleanupStage(path, windows.READ_CONTROL|windows.DELETE)
	if err != nil {
		return
	}
	d := os.NewFile(uintptr(h), path)
	defer d.Close()
	if i, e := d.Stat(); e == nil && os.SameFile(i, identity) && trustedEntry(path, d) {
		flag := byte(1)
		_ = windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &flag, 1)
	}
}

func inspectRetiredApp(dir string, installed *bundle.Product) error {
	return inspectWindowsTree(dir, nil, installed, false, false)
}

func removeRetiredApp(dir string, installed *bundle.Product) error {
	return retryCleanup(time.Now().Add(600*time.Millisecond), func() error { return inspectWindowsTree(dir, nil, installed, false, true) })
}

func checkInstalledTree(dir string, identity os.FileInfo, expected *bundle.Product, remove bool) error {
	if remove {
		return retryCleanup(time.Now().Add(600*time.Millisecond), func() error { return inspectWindowsTree(dir, identity, expected, true, true) })
	}
	return inspectWindowsTree(dir, identity, expected, true, false)
}

// Pin the entire small, bounded layout before deleting a single entry.
// Nothing added later can be recursively removed; a non-empty directory stays.
func inspectWindowsTree(dir string, identity os.FileInfo, expected *bundle.Product, withEntry, remove bool) error {
	var pinned []*os.File
	defer func() {
		for _, f := range pinned {
			if f != nil {
				_ = f.Close()
			}
		}
	}()
	allow := bundle.WindowsRemovalFilter()
	entry, record := false, false
	var deletion uint32
	if remove {
		deletion = windows.DELETE
	}
	var walk func(string, string) error
	walk = func(root, relative string) error {
		h, err := openCleanupStage(root, windows.READ_CONTROL|windows.FILE_LIST_DIRECTORY|deletion)
		if err != nil {
			return err
		}
		f := os.NewFile(uintptr(h), root)
		pinned = append(pinned, f)
		if !trustedEntry(root, f) {
			return errKeepInstallation
		}
		if relative == "" && identity != nil {
			if info, err := f.Stat(); err != nil || !os.SameFile(info, identity) {
				return errKeepInstallation
			}
		}
		const maxChildren = 64
		items, err := f.ReadDir(maxChildren + 1)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if len(items) > maxChildren {
			return errKeepInstallation
		}
		for _, item := range items {
			name := item.Name()
			if relative != "" {
				name = relative + "/" + name
			}
			if !allow(name, item.IsDir()) {
				return errKeepInstallation
			}
			p := filepath.Join(root, item.Name())
			if item.IsDir() {
				if err := walk(p, name); err != nil {
					return err
				}
				continue
			}
			file, err := openCleanupFile(p, windows.GENERIC_READ|deletion, windows.FILE_SHARE_READ)
			if err != nil {
				return err
			}
			pinned = append(pinned, file)
			if !trustedEntry(p, file) {
				return errKeepInstallation
			}
			switch name {
			case "YouYu.exe":
				entry = true
			case "resources/YouYu.json":
				record = true
				if expected != nil {
					var product bundle.Product
					b, e := io.ReadAll(io.LimitReader(file, 65537))
					if e != nil || len(b) > 65536 || json.Unmarshal(b, &product) != nil || product != *expected {
						return errKeepInstallation
					}
				}
			}
		}
		return nil
	}
	if err := walk(dir, ""); err != nil {
		return err
	}
	if expected != nil && (!record || entry != withEntry) {
		return errKeepInstallation
	}
	if !remove {
		return nil
	}
	for i := len(pinned) - 1; i >= 0; i-- {
		f := pinned[i]
		flag := byte(1)
		if err := windows.SetFileInformationByHandle(windows.Handle(f.Fd()), windows.FileDispositionInfo, &flag, 1); err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		pinned[i] = nil
	}
	return nil
}
