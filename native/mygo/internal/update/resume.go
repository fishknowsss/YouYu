package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

const (
	resumePrefix   = "youyu-"
	resumeSuffix   = ".part"
	resumeLifetime = 7 * 24 * time.Hour
)

var (
	errResumeBusy   = errors.New("已有更新正在下载")
	errResumeUnsafe = errors.New("无法安全使用更新缓存")
)

type partialFile struct {
	ctx          context.Context
	root         *os.Root
	lock, file   *os.File
	name, digest string
	size         int64
}

// Never use a version, URL or server-provided filename as a local path.
func resumeName(r Release) string {
	if !bundle.Digest(r.SHA256) || r.Size < 1 || r.Size > bundle.MaxDownload {
		return ""
	}
	return resumePrefix + r.SHA256 + resumeSuffix
}

func resumeDir(path string, create bool) (*os.Root, error) {
	if !filepath.IsAbs(path) || path != filepath.Clean(path) || path == filepath.Dir(path) {
		return nil, errResumeUnsafe
	}
	// Darwin aliases /tmp and /var to their /private counterparts.
	if runtime.GOOS == "darwin" && (strings.HasPrefix(path, "/tmp/") || strings.HasPrefix(path, "/var/")) {
		path = "/private" + path
	}
	base := filepath.VolumeName(path) + string(os.PathSeparator)
	dir, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	for part := range strings.SplitSeq(path[len(base):], string(os.PathSeparator)) {
		fi, err := dir.Lstat(part)
		if create && errors.Is(err, os.ErrNotExist) {
			if err = dir.Mkdir(part, 0700); err == nil || errors.Is(err, os.ErrExist) {
				fi, err = dir.Lstat(part)
			}
		}
		if err != nil {
			dir.Close()
			return nil, err
		}
		if !fi.IsDir() || resumeLink(fi) {
			dir.Close()
			return nil, errResumeUnsafe
		}
		next, err := dir.OpenRoot(part)
		dir.Close()
		if err != nil {
			return nil, err
		}
		opened, err := next.Stat(".")
		if err != nil || !os.SameFile(fi, opened) {
			next.Close()
			return nil, errResumeUnsafe
		}
		dir = next
	}
	fi, err := dir.Stat(".")
	if err != nil || !resumePrivate(fi) {
		dir.Close()
		return nil, errResumeUnsafe
	}
	return dir, nil
}

// Do not truncate or write until both the name and the handle have been checked.
func resumeFile(dir *os.Root, name string, write bool) (*os.File, error) {
	mode := os.O_RDONLY
	if write {
		mode = os.O_RDWR
	}
	fi, err := dir.Lstat(name)
	if errors.Is(err, os.ErrNotExist) && write {
		mode |= os.O_CREATE | os.O_EXCL
	} else if err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() || resumeLink(fi) || !resumePrivate(fi) {
		return nil, errResumeUnsafe
	}
	f, err := dir.OpenFile(name, mode|resumeOpenFlags, 0600)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !resumePrivate(opened) || !resumeSingle(f, opened) || fi != nil && !os.SameFile(fi, opened) {
		f.Close()
		return nil, errResumeUnsafe
	}
	return f, nil
}

func removeResume(dir *os.Root, name string, opened os.FileInfo) error {
	fi, err := dir.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !fi.Mode().IsRegular() || resumeLink(fi) || !os.SameFile(opened, fi) {
		return errResumeUnsafe
	}
	return dir.Remove(name)
}

func freshPartial(fi os.FileInfo, max int64) bool {
	return fi.Size() > 0 && fi.Size() <= max && time.Since(fi.ModTime()) <= resumeLifetime
}

func hasPartial(root string, r Release) bool {
	return partialSize(root, r) > 0
}

func partialSize(root string, r Release) int64 {
	name := resumeName(r)
	if name == "" {
		return 0
	}
	dir, err := resumeDir(root, false)
	if err != nil {
		return 0
	}
	defer dir.Close()
	f, err := resumeFile(dir, name, false)
	if err != nil {
		return 0
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !freshPartial(fi, r.Size) {
		return 0
	}
	return fi.Size()
}

// The directory lock protects eviction as well as writes. Keep one other
// recent blob so retries of the patch and full package can coexist.
func (p *partialFile) prune() error {
	folder, err := p.root.Open(".")
	if err != nil {
		return err
	}
	defer folder.Close()
	var newest os.FileInfo
	var saved string
	for {
		entries, err := folder.ReadDir(64)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := p.ctx.Err(); err != nil {
				return err
			}
			name := entry.Name()
			if name == p.name || !strings.HasPrefix(name, resumePrefix) || !strings.HasSuffix(name, resumeSuffix) ||
				!bundle.Digest(name[len(resumePrefix):len(name)-len(resumeSuffix)]) {
				continue
			}
			f, err := resumeFile(p.root, name, false)
			if err != nil {
				continue
			}
			fi, err := f.Stat()
			f.Close()
			if err != nil {
				return err
			}
			if freshPartial(fi, bundle.MaxDownload) && (newest == nil || fi.ModTime().After(newest.ModTime())) {
				newest, fi = fi, newest
				saved, name = name, saved
				if fi == nil {
					continue
				}
			}
			if err := removeResume(p.root, name, fi); err != nil {
				return err
			}
		}
	}
}

func openResume(ctx context.Context, root string, r Release) (*partialFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := resumeName(r)
	if name == "" {
		return nil, errResumeUnsafe
	}
	dir, err := resumeDir(root, true)
	if err != nil {
		return nil, err
	}
	lock, err := resumeFile(dir, ".youyu-resume.lock", true)
	if err != nil {
		dir.Close()
		// A competing writer created the lock after the initial Lstat.
		if errors.Is(err, os.ErrExist) {
			return nil, errResumeBusy
		}
		return nil, err
	}
	p := &partialFile{ctx: ctx, root: dir, lock: lock, name: name, digest: r.SHA256, size: r.Size}
	if err = lockResume(lock); err == nil {
		err = p.prune()
	}
	if err == nil {
		p.file, err = resumeFile(dir, name, true)
	}
	if err != nil {
		p.close(true)
		return nil, err
	}
	f := p.file
	// A killed process may leave any prefix, including the complete file.
	// The signed hash is checked again before installation, never inferred from length.
	fi, err := f.Stat()
	if err == nil && !freshPartial(fi, r.Size) && fi.Size() != 0 {
		err = f.Truncate(0)
	}
	if err == nil {
		_, err = f.Seek(0, io.SeekEnd)
	}
	if err != nil {
		p.close(true)
		return nil, err
	}
	return p, nil
}

func (p *partialFile) close(keep bool) error {
	if p.root == nil {
		return nil
	}
	defer p.lock.Close()
	defer p.root.Close()
	dir := p.root
	p.root = nil
	if p.file == nil {
		return nil
	}
	f := p.file
	p.file = nil
	fi, err := f.Stat()
	if err != nil || !resumeSingle(f, fi) {
		f.Close()
		return errResumeUnsafe
	}
	if keep && fi.Size() > 0 && fi.Size() <= p.size {
		return errors.Join(f.Sync(), f.Close())
	}
	if err := f.Close(); err != nil {
		return err
	}
	return removeResume(dir, p.name, fi)
}

// A cache and a private staging directory can be on different volumes.
// Copy from the held handle; never rename or overwrite a caller's existing file.
func (p *partialFile) finish(destPath string) (err error) {
	if p.file == nil {
		return os.ErrClosed
	}
	defer func() { _ = p.close(err != nil && err != errDamaged) }()
	if err = p.ctx.Err(); err != nil {
		return err
	}
	info, err := p.file.Stat()
	if err != nil {
		return err
	}
	if info.Size() < p.size {
		return io.ErrUnexpectedEOF
	}
	if info.Size() != p.size || !resumeSingle(p.file, info) {
		return errDamaged
	}
	if filepath.Clean(destPath) != destPath {
		return errResumeUnsafe
	}
	dir, err := resumeDir(filepath.Dir(destPath), false)
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(destPath)
	dest, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	fi, err := dest.Stat()
	if err != nil {
		dest.Close()
		return err
	}
	h := sha256.New()
	input := io.NewSectionReader(p.file, 0, p.size+1)
	n, err := io.Copy(io.MultiWriter(dest, h), input)
	if err == nil && (n != p.size || hex.EncodeToString(h.Sum(nil)) != p.digest) {
		err = errDamaged
	}
	if err == nil {
		err = p.ctx.Err()
	}
	if err == nil {
		err = dest.Sync()
	}
	if e := dest.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = removeResume(dir, name, fi)
	}
	return err
}
