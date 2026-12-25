package main

import (
	"errors"
	"os"

	"github.com/ebitengine/purego/objc"
	"golang.org/x/sys/unix"
)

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
