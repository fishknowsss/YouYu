package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/ebitengine/purego/objc"
	"golang.org/x/sys/unix"
)

func instanceSocketPath(_, file string) (string, error) {
	for _, dir := range []string{os.Getenv("XDG_RUNTIME_DIR"), os.TempDir()} {
		if dir != "" && len(filepath.Join(dir, file)) < 100 {
			return filepath.Join(dir, file), nil
		}
	}
	return filepath.Join("/tmp", file), nil
}

func instanceIdentifier() string {
	bundle := objc.ID(objc.GetClass("NSBundle")).Send(objc.RegisterName("mainBundle"))
	if id := bundle.Send(objc.RegisterName("bundleIdentifier")); id != 0 {
		return objc.Send[string](id, objc.RegisterName("UTF8String"))
	}
	return "studio.youyu.mac"
}

func instanceForeground() {}

func lockInstance(f *os.File) (bool, error) {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

func staleInstanceSocket(err error) bool {
	return errors.Is(err, unix.ECONNREFUSED) || errors.Is(err, os.ErrNotExist)
}

func registerSocket(*os.File, string, os.FileInfo)      {}
func registeredSocket(_ *os.File, socket string) string { return socket }
