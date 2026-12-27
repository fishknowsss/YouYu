package bundle

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Pack writes a single application, without user data, into an archive that
// can also be read by the previous Mac updater.
func Pack(dir, target, version string, w io.Writer) error {
	return PackLevel(dir, target, version, gzip.BestCompression, w)
}

// PackLevel writes the same single-member tar.gz archive with the caller's
// gzip compression level so test round-trips do not pay BestCompression cost.
func PackLevel(dir, target, version string, level int, w io.Writer) (err error) {
	root, err := openBundle(dir, target)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err = inspectBuild(root, target, version); err != nil {
		return err
	}
	gz, err := gzip.NewWriterLevel(w, level)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, gz.Close()) }()
	return writeTar(root, target, version, false, gz)
}

// InstalledTar reproduces the build's canonical byte stream from the installed
// product only. Never include user data or parse an executable in the updater.
func InstalledTar(dir, target, version string, w io.Writer) error {
	root, err := openBundle(dir, target)
	if err != nil {
		return err
	}
	defer root.Close()
	return writeTar(root, target, version, true, w)
}

func writeTar(root *os.Root, target, version string, ignoreShell bool, w io.Writer) (err error) {
	tw := tar.NewWriter(w)
	defer func() { err = errors.Join(err, tw.Close()) }()
	_, err = walkLayout(root.FS(), target, version, ignoreShell, func(n string, size int64) error {
		name := n
		if target == Mac {
			name = "YouYu.app/" + n
		}
		mode := int64(0644)
		if executable(target, n) {
			mode = 0755
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: size, Mode: mode, Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		f, err := root.Open(n)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	return err
}

// Extract accepts an empty, private staging directory. The caller owns it and
// discards the entire staging area on any error. No link, device or duplicate
// entry may point outside it or replace an already checked member.
func Extract(ctx context.Context, src io.Reader, dir, target, version string) error {
	if target != Windows && target != Mac || !ValidVersion(version) {
		return errors.New("未知安装目标")
	}
	stat, err := os.Lstat(dir)
	if err != nil || !stat.IsDir() || stat.Mode()&os.ModeSymlink != 0 {
		return errors.New("临时目录无效")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if entries, err := fs.ReadDir(root.FS(), "."); err != nil || len(entries) != 0 {
		return errors.New("临时目录不为空")
	}
	r := bufio.NewReader(src)
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	gz.Multistream(false)
	tr := tar.NewReader(io.LimitReader(gz, maxExpanded+8<<20))
	var total int64
	seen := map[string]bool{}
	layout := list(target)
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := h.Name
		if target == Mac {
			var ok bool
			if name, ok = strings.CutPrefix(name, "YouYu.app/"); !ok {
				return errors.New("应用目录不匹配")
			}
		}
		key := strings.ToLower(name)
		if !validName(name) || seen[key] || len(seen) >= maxFiles || h.Typeflag != tar.TypeReg || h.Linkname != "" || h.Size <= 0 || h.Size > maxFile || total+h.Size > maxExpanded {
			return errors.New("安装包结构异常")
		}
		if err = layout.accept(name); err != nil {
			return err
		}
		seen[key] = true
		total += h.Size
		if err = root.MkdirAll(filepath.FromSlash(path.Dir(name)), 0755); err != nil {
			return err
		}
		mode := fs.FileMode(0644)
		if executable(target, name) {
			mode = 0755
		}
		f, err := root.OpenFile(filepath.FromSlash(name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		n, writeErr := io.Copy(f, tr)
		if err = errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
			return err
		}
		if n != h.Size {
			return io.ErrUnexpectedEOF
		}
	}
	// Force gzip CRC verification. Extra compressed members or trailing bytes
	// are not part of the signed, canonical payload.
	if _, err = gz.Read(make([]byte, 1)); err != io.EOF {
		return errors.New("安装包校验失败")
	}
	if _, err = r.Peek(1); err != io.EOF {
		return errors.New("安装包含多余数据")
	}
	_, err = layout.finish(root.FS(), target, version)
	return err
}
