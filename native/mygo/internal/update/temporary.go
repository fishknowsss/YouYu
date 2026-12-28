package update

import (
	"errors"
	"os"
	"path/filepath"
)

// Remember file IDs from handles (Windows path metadata can be lazy).
// A failed exclusive create never gives this download ownership of that name.
func temporaryInfo(path string) (os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

func (f *File) Remove() error {
	if f.dirID == nil {
		return nil
	}
	if f.entry != nil {
		if filepath.Dir(f.Path) != f.dir {
			return errResumeUnsafe
		}
		if err := removeTemporary(f.Path, f.entry); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := removeTemporary(f.dir, f.dirID); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (f *File) ready() (*File, error) {
	entry, err := temporaryInfo(f.Path)
	if err != nil || !entry.Mode().IsRegular() {
		return nil, errWrite
	}
	f.entry = entry
	return f, nil
}
