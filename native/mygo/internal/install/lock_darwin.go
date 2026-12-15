package install

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

func lock(parent string) (func(), error) {
	f, err := os.Open(parent)
	if err != nil {
		return nil, err
	}
	if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		f.Close()
		return nil, errors.New("已有安装程序正在运行")
	}
	return func() { f.Close() }, nil
}
