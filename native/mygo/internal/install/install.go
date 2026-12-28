// Package install stages authenticated application files next to the installed
// copy. Profile storage is outside both trees and never participates in a swap.
package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

// Content describes an authenticated, uncompressed application tar.
type Content struct {
	From   string
	Size   int64
	SHA256 string
}

type Plan struct {
	Destination string
	Target      string
	Version     string
	Content     *Content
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
	// AfterSuccess runs after Activate succeeds and .previous is removed.
	AfterSuccess func()
	Progress     func(percent int, stage string)
}

func (p Plan) report(percent int, stage string) {
	if p.Progress != nil {
		p.Progress(percent, stage)
	}
}

func (p Plan) extract(ctx context.Context, archive io.Reader, stage string) error {
	c := p.Content
	if c == nil {
		return bundle.Extract(ctx, archive, stage, p.Target, p.Version)
	}
	if c.Size <= 0 || c.Size > 264<<20 || !bundle.Digest(c.SHA256) {
		return errors.New("更新内容无效")
	}
	h := sha256.New()
	input := &io.LimitedReader{R: archive, N: c.Size + 1}
	if err := bundle.ExtractTar(ctx, io.TeeReader(input, h), stage, p.Target, p.Version); err != nil {
		return err
	}
	if input.N != 1 || hex.EncodeToString(h.Sum(nil)) != c.SHA256 {
		return errors.New("更新内容损坏")
	}
	return nil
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
	p.report(12, "正在检查安装环境...")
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

	scratch, err := os.MkdirTemp(parent, ".youyu-")
	if err != nil {
		return err
	}
	scratchID, err := directoryIdentity(scratch)
	if err != nil {
		return err
	}
	defer discardScratch(scratch, scratchID)

	previous := filepath.Join(parent, "."+name+".previous")
	old, err := readInstallation(dest, p.Target, false)
	if err != nil {
		return err
	}
	backup, backupErr := inspectBackupIfPresent(previous, p.Target)
	if backupErr != nil {
		// A partial backup is not a rollback candidate. Preserve the original
		// tree even if extraction or activation of the new version fails.
		if _, e := directoryIdentity(previous); e != nil {
			return backupErr
		}
		if e := preserveInstallation(previous, parent, filepath.Base(previous)); e != nil {
			return errors.New("无法安全保留上次的备份，请检查文件权限后重试")
		}
	}
	// Recover an interrupted rename before attempting a new installation.
	if backup != nil && old == nil {
		if err = backup.move(previous, dest); err != nil {
			return errors.New("无法恢复上一版本")
		}
		old, backup = backup, nil
	}
	if c := p.Content; c != nil && (old == nil || old.Version != c.From || !bundle.Newer(p.Version, c.From)) {
		return errors.New("安装版本已变化，请重新检查更新")
	}
	if old != nil && bundle.Newer(old.Version, p.Version) {
		return errors.New("已安装更新版本，请使用当前版本或从备份恢复")
	}

	p.report(30, "正在解压并校验应用文件...")
	stage := filepath.Join(scratch, name)
	if err = os.Mkdir(stage, 0755); err != nil {
		return err
	}
	id, err := directoryIdentity(stage)
	if err != nil {
		return err
	}
	candidate := &installation{id: id}
	defer func() {
		if stage != "" {
			candidate.retire(stage, parent, name)
		}
	}()
	if err = p.extract(ctx, archive, stage); err != nil {
		return err
	}
	product, err := bundle.ReadProduct(stage, p.Target)
	if err != nil || product.Version != p.Version {
		return errKeepInstallation
	}
	candidate.Product = &product
	if err = ctx.Err(); err != nil {
		return err
	}
	p.report(60, "正在准备替换旧版本...")
	if p.Prepared != nil {
		if err = p.Prepared(); err != nil {
			return err
		}
	}

	entry := filepath.Join(dest, bundle.EntryPoint(p.Target))
	relaunch := func() error {
		if old != nil && p.Restore != nil {
			if !sameDirectory(dest, old.id) {
				return errKeepInstallation
			}
			return p.Restore(entry)
		}
		return nil
	}
	p.report(72, "正在更新安装目录...")
	if backup != nil {
		if !sameDirectory(previous, backup.id) {
			return errors.Join(errKeepInstallation, relaunch())
		}
		// A previous replacement ended before readiness was confirmed. Keep
		// its known-good predecessor as the fallback for this attempt.
		unconfirmed := filepath.Join(scratch, "unconfirmed")
		if err = old.move(dest, unconfirmed); err != nil {
			return errors.Join(describeDirLockError(dest, "安装目录被占用，请退出 YouYu 后重试"), relaunch())
		}
		defer old.retire(unconfirmed, parent, name)
		old = backup
	} else if old != nil {
		if err = old.move(dest, previous); err != nil {
			return errors.Join(describeDirLockError(dest, "安装目录被占用，请退出 YouYu 后重试"), relaunch())
		}
	}

	rollback := func(reason error, swapped, registered bool) error {
		if swapped {
			failed := filepath.Join(scratch, "failed")
			if e := candidate.move(dest, failed); e != nil {
				return errors.Join(reason, errors.New("无法移走未启动的新版本，已保留备份"))
			}
			defer candidate.retire(failed, parent, name)
		}
		version := ""
		if old != nil {
			if e := old.move(previous, dest); e != nil {
				return errors.Join(reason, errors.New("未能恢复原目录，已保留备份"))
			}
			version = old.Version
		}
		if registered && p.Register != nil {
			reason = errors.Join(reason, p.Register(version))
		}
		return errors.Join(reason, relaunch())
	}
	if err = candidate.move(stage, dest); err != nil {
		return rollback(errors.New("无法写入安装目录，请检查目录占用或权限后重试"), false, false)
	}
	stage = ""
	p.report(82, "正在更新快捷方式与系统注册...")
	if p.Register != nil {
		if err = p.Register(p.Version); err != nil {
			return rollback(err, true, true)
		}
	}
	p.report(90, "正在启动 YouYu...")
	if err = p.Activate(ctx, entry, p.Version); err != nil {
		return rollback(err, true, true)
	}
	if !sameDirectory(dest, candidate.id) {
		return errors.New("新版安装目录已变化，已保留备份")
	}
	if old != nil {
		// Move .previous aside before deleting so a transient lock during removal
		// never leaves a half-deleted backup at the canonical recovery path.
		retiredPrevious := filepath.Join(scratch, "previous")
		if old.move(previous, retiredPrevious) == nil {
			old.retire(retiredPrevious, parent, name)
		}
	}
	if p.AfterSuccess != nil {
		p.AfterSuccess()
	}
	p.report(100, "安装完成")
	return nil
}

func isIgnorableShellMeta(name string) bool {
	return strings.EqualFold(name, "desktop.ini") || strings.EqualFold(name, "thumbs.db")
}

func inspectIfPresent(path, target string) (*bundle.Product, error) {
	app, err := readInstallation(path, target, false)
	if err != nil || app == nil {
		return nil, err
	}
	if err = checkInstalledTree(path, app.id, app.Product, false); err != nil {
		return nil, errKeepInstallation
	}
	return app.Product, nil
}

// Never reactivate an incomplete backup, or one containing links or user data.
func inspectBackupIfPresent(path, target string) (*installation, error) {
	app, err := readInstallation(path, target, true)
	if err != nil || app == nil {
		return nil, err
	}
	if err = checkInstalledTree(path, app.id, app.Product, false); err != nil {
		return nil, errKeepInstallation
	}
	return app, nil
}

// CleanDownload removes only the known update file in its per-download
// temporary directory. Never recursively remove the installer's parent.
func CleanDownload(file, version string) {
	parent := filepath.Dir(file)
	if filepath.Base(file) != "YouYu-"+version+"-x64.exe" || !strings.HasPrefix(filepath.Base(parent), "YouYu-update-") {
		return
	}
	tmp, err := filepath.Abs(os.TempDir())
	if err != nil || !samePath(filepath.Dir(parent), tmp) {
		return
	}
	if removeFileWithRetry(file) == nil {
		_ = os.Remove(parent)
	}
}

const cleanupPrefix = ".youyu-uninstall-"

// cleanStaleStagingDirs sweeps leftover hidden YouYu staging directories inside
// parent (never reparse points, never exclude, never the live app directory).
func cleanStaleStagingDirs(parent, exclude string) {
	if parent == "" {
		return
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !isOwnedStagingArtifact(name, exclude) {
			continue
		}
		full := filepath.Join(parent, name)
		info, lerr := os.Lstat(full)
		if lerr != nil || !info.IsDir() || isReparsePoint(full, info) {
			continue
		}
		if strings.HasPrefix(name, cleanupPrefix) {
			// A failed or interrupted uninstall may hold the original program
			// or unrelated files. Never recursively remove its private stage.
			reference := filepath.Join(parent, "YouYu", "YouYu.exe")
			if exclude != "" {
				reference = filepath.Join(parent, exclude, "YouYu.exe")
			}
			sweepRetiredHelper(full, reference)
			continue
		}
		_ = removeAllWithRetry(full)
	}
}

// CleanStaleDownloads removes abandoned %TEMP%\YouYu-update-* directories while
// never touching activePath's parent directory or reparse points.
func CleanStaleDownloads(activePath string, minAge time.Duration) {
	tmp, err := filepath.Abs(os.TempDir())
	if err != nil || tmp == "" {
		return
	}
	var skipDir string
	if activePath != "" {
		if abs, e := filepath.Abs(activePath); e == nil {
			skipDir = filepath.Dir(abs)
		}
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-minAge)
	for _, entry := range entries {
		name := entry.Name()
		if !isOwnedUpdateTempDir(name) {
			continue
		}
		full := filepath.Join(tmp, name)
		if skipDir != "" && strings.EqualFold(filepath.Clean(full), filepath.Clean(skipDir)) {
			continue
		}
		info, lerr := os.Lstat(full)
		if lerr != nil || !info.IsDir() || isReparsePoint(full, info) {
			continue
		}
		if minAge > 0 && info.ModTime().After(cutoff) {
			continue
		}
		_ = os.RemoveAll(full)
	}
}
