// Package delta reconstructs a desktop release from an installed application.
// The caller must authenticate the patch before applying it and verify the
// resulting release using the standard, independently signed full-file digest.
package delta

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/klauspost/compress/zstd"
)

const (
	magic       = "YYDELTA1"
	maxTar      = 264 << 20 // bundle expansion limit plus tar headers and padding
	maxWindow   = 4 << 20
	maxCommands = 1 << 20
)

var errInvalid = errors.New("增量更新文件无效")

// Little endian header followed by a single compressed instruction stream.
// Windows stores its installer before and after the embedded gzip payload.
// Mac has no envelope. The dictionary always excludes the old installer.
type header struct {
	Magic                   [8]byte
	Base, Output            [sha256.Size]byte
	Prefix, Payload, Suffix uint32
}

type limitedWriter struct {
	ctx  context.Context
	w    io.Writer
	left int64
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if int64(len(p)) > w.left {
		return 0, errInvalid
	}
	n, err := w.w.Write(p)
	w.left -= int64(n)
	return n, err
}

func exclusive(path string, write func(*os.File) error) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = errors.Join(write(f), f.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// Apply creates destPath exclusively and removes partial output on failure.
func Apply(ctx context.Context, target, from, installedDir, patchPath, destPath string, expectedSize int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !bundle.DesktopVersion(from) || expectedSize < 1 || expectedSize > bundle.MaxDownload {
		return errInvalid
	}
	st, err := os.Lstat(patchPath)
	if err != nil || !st.Mode().IsRegular() || st.Size() > bundle.MaxDownload {
		return errInvalid
	}
	patch, err := os.Open(patchPath)
	if err != nil {
		return err
	}
	defer patch.Close()
	var h header
	if err = binary.Read(patch, binary.LittleEndian, &h); err != nil || string(h.Magic[:]) != magic || h.Payload == 0 || h.Payload > maxTar || int64(h.Prefix)+int64(h.Suffix) >= expectedSize {
		return errInvalid
	}
	switch target {
	case bundle.Windows:
		if h.Prefix == 0 {
			return errInvalid
		}
	case bundle.Mac:
		if h.Prefix != 0 || h.Suffix != 0 {
			return errInvalid
		}
	default:
		return errInvalid
	}
	base, err := os.CreateTemp(filepath.Dir(destPath), ".youyu-base-*")
	if err != nil {
		return err
	}
	defer os.Remove(base.Name())
	defer base.Close()
	hash := sha256.New()
	src := &limitedWriter{ctx, io.MultiWriter(base, hash), maxTar}
	if err = bundle.InstalledTar(installedDir, target, from, src); err != nil {
		return err
	}
	if !bytes.Equal(hash.Sum(nil), h.Base[:]) {
		return errInvalid
	}
	decoder, err := zstd.NewReader(io.LimitReader(patch, bundle.MaxDownload), zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(maxWindow), zstd.WithDecoderLowmem(true))
	if err != nil {
		return err
	}
	defer decoder.Close()
	return exclusive(destPath, func(dest *os.File) error {
		hash.Reset()
		out := &limitedWriter{ctx, io.MultiWriter(dest, hash), expectedSize}
		if err := restore(bufio.NewReader(decoder), out, base, maxTar-src.left, h); err != nil {
			return err
		}
		if out.left != 0 || !bytes.Equal(hash.Sum(nil), h.Output[:]) {
			return errInvalid
		}
		return ctx.Err()
	})
}

func restore(src *bufio.Reader, dst *limitedWriter, base io.ReaderAt, baseSize int64, h header) error {
	if _, err := io.CopyN(dst, src, int64(h.Prefix)); err != nil {
		return err
	}
	gz, err := gzip.NewWriterLevel(dst, gzip.BestCompression)
	if err != nil {
		return err
	}
	if err := replay(src, &limitedWriter{dst.ctx, gz, int64(h.Payload)}, base, baseSize); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if _, err := io.CopyN(dst, src, int64(h.Suffix)); err != nil {
		return err
	}
	if _, err := src.ReadByte(); err != io.EOF {
		return errInvalid
	}
	return nil
}

// A command encodes length<<1, with bit 0 selecting an old range (signed
// offset relative to the previous copy end) instead of literal bytes.
func replay(src *bufio.Reader, dst *limitedWriter, base io.ReaderAt, baseSize int64) error {
	var prev int64
	scratch := make([]byte, 32<<10)
	for count := 0; dst.left > 0; count++ {
		tag, err := binary.ReadUvarint(src)
		n := int64(tag >> 1)
		if count >= maxCommands || err != nil || n == 0 || n > dst.left {
			return errInvalid
		}
		copyOld := tag&1 != 0
		if copyOld {
			diff, err := binary.ReadVarint(src)
			if err != nil || diff < -prev || diff > baseSize-prev-n {
				return errInvalid
			}
			prev += diff
		}
		for n > 0 {
			part := scratch[:min(int64(len(scratch)), n)]
			if copyOld {
				_, err = base.ReadAt(part, prev)
				prev += int64(len(part))
			} else {
				_, err = io.ReadFull(src, part)
			}
			if err != nil {
				return err
			}
			if _, err = dst.Write(part); err != nil {
				return err
			}
			n -= int64(len(part))
		}
	}
	return nil
}
