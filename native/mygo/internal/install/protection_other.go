//go:build !windows

package install

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func moveInstallation(from, to string) error { return renamePath(from, to) }

func discardScratch(path string, identity os.FileInfo) {
	if sameDirectory(path, identity) {
		_ = os.Remove(path)
	}
}

func checkInstalledTree(dir string, identity os.FileInfo, expected *bundle.Product, remove bool) error {
	if identity != nil && !sameDirectory(dir, identity) {
		return errKeepInstallation
	}
	if expected != nil && expected.Target == bundle.Windows {
		allow := bundle.WindowsRemovalFilter()
		err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if name == dir {
				return nil
			}
			info, e := entry.Info()
			if e != nil {
				return e
			}
			relative, e := filepath.Rel(dir, name)
			if e != nil || !allow(filepath.ToSlash(relative), entry.IsDir()) || !entry.IsDir() && (!info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1) {
				return errKeepInstallation
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	if !remove {
		return nil
	}
	if expected != nil && expected.Target == bundle.Mac {
		if v, e := bundle.Inventory(dir, expected.Target); e != nil || v != *expected {
			return errKeepInstallation
		}
	}
	return removeAllWithRetry(dir)
}
