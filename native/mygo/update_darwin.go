package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

func confirmInstallation() error { return install.Confirm("ready " + productVersion) }
func currentApp() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if filepath.Base(parent) != "YouYu.app" || filepath.Join(parent, bundle.EntryPoint(bundle.Mac)) != exe {
		return "", errors.New("请先将 YouYu 放入应用程序文件夹")
	}
	return parent, nil
}

func canApplyUpdate() bool {
	app, err := currentApp()
	return err == nil && syscall.Access(filepath.Dir(app), 2) == nil
}

func stageUpdate(ctx context.Context, file *update.File, r update.Release) (*install.Pending, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(file.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	defer file.Remove()
	meta, _ := json.Marshal(r)
	cmd := exec.Command(exe, install.ApplyArgument, string(meta))
	cmd.ExtraFiles = []*os.File{f}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	return install.Start(ctx, cmd, "staged "+r.Version)
}

// Run from the installed binary. No arbitrary destination, executable path,
// archive path, or verification key is accepted on the command line.
func applyMacUpdate(raw string) error {
	app, err := currentApp()
	if err != nil {
		return err
	}
	var r update.Release
	if json.Unmarshal([]byte(raw), &r) != nil || !r.Authentic(updatePublicKey, bundle.Mac) || !bundle.Newer(r.Version, productVersion) {
		return errors.New("更新信息签名无效")
	}
	f := os.NewFile(3, "update")
	if f == nil {
		return errors.New("未收到更新文件")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != r.Size {
		return errors.New("更新文件无效")
	}
	parent := os.Getppid()
	digest := sha256.New()
	plan := install.Plan{
		Destination: app, Target: bundle.Mac, Version: r.Version,
		Activate: install.Launch, Restore: install.Relaunch,
		Prepared: func() error {
			if hex.EncodeToString(digest.Sum(nil)) != r.SHA256 {
				return errors.New("更新文件损坏")
			}
			if err := install.Confirm("staged " + r.Version); err != nil {
				return err
			}
			for until := time.Now().Add(15 * time.Second); time.Now().Before(until); {
				if os.Getppid() != parent {
					if next := r.TunnelSuccessor(updatePublicKey, tunnelHelperCDHash); validCodeHash(next) {
						trustNextHost(next)
					}
					return nil
				}
				time.Sleep(50 * time.Millisecond)
			}
			return errors.New("原版本未退出")
		},
	}
	return plan.Apply(context.Background(), io.TeeReader(f, digest))
}
