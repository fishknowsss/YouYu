// Package install stages authenticated application files next to the installed
// copy. Profile storage is outside both trees and never participates in a swap.
package install

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

type Plan struct {
	Destination string
	Target      string
	Version     string
	// BeforeInspect runs while holding the parent install lock before inspecting
	// Destination. If returned, rollback runs under the same lock on failure.
	BeforeInspect func() (rollback func() error, err error)
	// Prepared runs after extraction and before the first directory rename.
	// The update worker waits here for a successful application shutdown.
	Prepared func() error
	// Register updates per-user launcher entries. An empty version removes them.
	Register func(string) error
	// Activate must only return success when the new main window has mounted.
	Activate func(context.Context, string, string) error
	Restore  func(string) error
}

func (p Plan) Apply(ctx context.Context, archive io.Reader) (err error) {
	name := "YouYu"
	if p.Target == bundle.Mac {
		name += ".app"
	}
	dest := filepath.Clean(p.Destination)
	if !filepath.IsAbs(dest) || filepath.Base(dest) != name || p.Activate == nil || !bundle.DesktopVersion(p.Version) {
		return errors.New("安装位置或版本无效")
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	release, err := lock(parent)
	if err != nil {
		return err
	}
	defer release()

	if p.BeforeInspect != nil {
		beforeRollback, beforeErr := p.BeforeInspect()
		if beforeErr != nil {
			return beforeErr
		}
		if beforeRollback != nil {
			defer func() {
				if err != nil {
					err = errors.Join(err, beforeRollback())
				}
			}()
		}
	}

	previous := filepath.Join(parent, "."+name+".previous")
	old, err := inspectIfPresent(dest, p.Target)
	if err != nil {
		return err
	}
	backup, err := inspectIfPresent(previous, p.Target)
	if err != nil {
		return err
	}
	// Recover an interrupted rename before attempting a new installation.
	if backup != nil && old == nil {
		if err = os.Rename(previous, dest); err != nil {
			return errors.New("无法恢复上一版本")
		}
		old, backup = backup, nil
	}
	if old != nil && bundle.Newer(old.Version, p.Version) {
		return errors.New("已安装更新版本，请使用当前版本或从备份恢复")
	}
	scratch, err := os.MkdirTemp(parent, ".youyu-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	stage := filepath.Join(scratch, name)
	if err = os.Mkdir(stage, 0755); err != nil {
		return err
	}
	if err = bundle.Extract(ctx, archive, stage, p.Target, p.Version); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if p.Prepared != nil {
		if err = p.Prepared(); err != nil {
			return err
		}
	}

	entry := filepath.Join(dest, bundle.EntryPoint(p.Target))
	relaunch := func() error {
		if old != nil && p.Restore != nil {
			return p.Restore(entry)
		}
		return nil
	}
	if backup != nil {
		// A previous replacement ended before readiness was confirmed. Keep
		// its known-good predecessor as the fallback for this attempt.
		if err = os.Rename(dest, filepath.Join(scratch, "unconfirmed")); err != nil {
			return errors.Join(err, relaunch())
		}
		old = backup
	} else if old != nil {
		if err = os.Rename(dest, previous); err != nil {
			return errors.Join(errors.New("请退出正在运行的 YouYu 后重试"), relaunch())
		}
	}

	rollback := func(reason error, swapped, registered bool) error {
		if swapped {
			if e := os.Rename(dest, filepath.Join(scratch, "failed")); e != nil {
				return errors.Join(reason, errors.New("无法移走未启动的新版本，已保留备份"))
			}
		}
		version := ""
		if old != nil {
			if e := os.Rename(previous, dest); e != nil {
				return errors.Join(reason, errors.New("未能恢复原目录，已保留备份"))
			}
			version = old.Version
		}
		if registered && p.Register != nil {
			reason = errors.Join(reason, p.Register(version))
		}
		return errors.Join(reason, relaunch())
	}
	if err = os.Rename(stage, dest); err != nil {
		return rollback(err, false, false)
	}
	if p.Register != nil {
		if err = p.Register(p.Version); err != nil {
			return rollback(err, true, true)
		}
	}
	if err = p.Activate(ctx, entry, p.Version); err != nil {
		return rollback(err, true, true)
	}
	if old != nil {
		// Removal is confined to the application we moved. If a file remains
		// locked, leave it for manual recovery, never roll back a healthy app.
		_ = os.RemoveAll(previous)
	}
	return nil
}

func inspectIfPresent(path, target string) (*bundle.Product, error) {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return nil, nil
	}
	v, err := bundle.Inventory(path, target)
	if err != nil {
		return nil, errors.New("目标目录含其他文件或安装不完整，已保留原件")
	}
	return &v, nil
}

// CleanDownload removes only the known update file in its per-download
// temporary directory. Never recursively remove the installer's parent.
func CleanDownload(file, version string) {
	parent := filepath.Dir(file)
	if filepath.Base(file) != "YouYu-"+version+"-x64.exe" || !strings.HasPrefix(filepath.Base(parent), "YouYu-update-") {
		return
	}
	tmp, err := filepath.Abs(os.TempDir())
	if err != nil || !strings.EqualFold(filepath.Dir(parent), tmp) {
		return
	}
	if os.Remove(file) == nil {
		_ = os.Remove(parent)
	}
}
