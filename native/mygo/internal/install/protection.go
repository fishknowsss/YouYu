package install

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

var errKeepInstallation = errors.New("安装目录含有无法确认归属的文件，请先移走个人文件后重试")

type installation struct {
	*bundle.Product
	id os.FileInfo
}

// Windows path-based Stat can resolve a file ID lazily, after a replacement.
func directoryIdentity(path string) (os.FileInfo, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() || isReparsePoint(path, st) {
		return nil, errKeepInstallation
	}
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Stat()
}

func sameDirectory(path string, expected os.FileInfo) bool {
	id, e := directoryIdentity(path)
	return e == nil && os.SameFile(id, expected)
}

func readInstallation(path, target string, backup bool) (*installation, error) {
	id, err := directoryIdentity(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	read := bundle.ReadProduct
	if backup {
		read = bundle.Inventory
	}
	v, err := read(path, target)
	if err != nil {
		return nil, errors.New("安装目录不完整，已保留原件")
	}
	return &installation{Product: &v, id: id}, nil
}

func (app *installation) move(from, to string) error {
	if !sameDirectory(from, app.id) {
		return errKeepInstallation
	}
	return moveInstallation(from, to)
}

// Preserve ambiguous trees outside both setup scratch space and the legacy
// .youyu-* sweep namespace. Never merge with or replace a previous recovery.
func preserveInstallation(path, parent, name string) error {
	dst, err := os.MkdirTemp(parent, "YouYu-preserved-")
	if err != nil {
		return err
	}
	id, err := directoryIdentity(dst)
	if err != nil {
		return err
	}
	if err = moveInstallation(path, filepath.Join(dst, name)); err != nil {
		discardScratch(dst, id)
	}
	return err
}

func (app *installation) retire(path, parent, name string) {
	if !sameDirectory(path, app.id) {
		return
	}
	if err := checkInstalledTree(path, app.id, app.Product, true); err != nil && sameDirectory(path, app.id) {
		_ = preserveInstallation(path, parent, name)
	}
}
