package delta

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/klauspost/compress/zstd"
)

func TestPublishedContent(t *testing.T) {
	old, next := os.Getenv("YOUYU_DELTA_OLD"), os.Getenv("YOUYU_DELTA_NEW")
	from, target := os.Getenv("YOUYU_DELTA_FROM"), os.Getenv("YOUYU_DELTA_TARGET")
	patch := os.Getenv("YOUYU_CONTENT_PATCH")
	if old == "" && next == "" && from == "" && target == "" && patch == "" {
		t.Skip("requires two isolated public release assets")
	}
	ctx := t.Context()
	dir := baseDir(t, old, target, from)
	if patch == "" {
		patch = filepath.Join(t.TempDir(), "update.yyd")
		_, err := GenerateContent(ctx, target, from, old, next, patch)
		must(t, err)
	}
	data := read(t, patch)
	var h contentHeader
	must(t, binary.Read(bytes.NewReader(data), binary.LittleEndian, &h))
	want, err := readImage(ctx, next, target)
	must(t, err)
	dest := filepath.Join(t.TempDir(), "app.tar")
	now := time.Now()
	must(t, ApplyContent(ctx, target, from, dir, patch, dest, int64(len(want.raw)), h.algorithm()))
	elapsed := time.Since(now)
	if !bytes.Equal(want.raw, read(t, dest)) {
		t.Fatal("content differs from public release")
	}
	t.Logf("%s from %s: %s %d patch bytes, %d raw bytes, byte-identical in %v", target, from, h.algorithm(), len(data), len(want.raw), elapsed)
}

func TestContentRoundTrip(t *testing.T) {
	for _, tc := range []struct{ target, version, method string }{
		{bundle.Mac, "2.4.6", "copy"},
		{bundle.Windows, "2.4.7", "add"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			const from = "2.4.5"
			ctx := t.Context()
			old, next := fixture(t, tc.target, from), fixture(t, tc.target, tc.version)
			img, err := readImage(ctx, next, tc.target)
			must(t, err)
			if tc.target == bundle.Windows {
				next = zstdImage(t, img.raw)
			}
			patch := filepath.Join(t.TempDir(), "content.yyd")
			info, err := GenerateContent(ctx, tc.target, from, old, next, patch)
			must(t, err)
			digest := sha256.Sum256(img.raw)
			if info.Algorithm != tc.method || info.Size != int64(len(img.raw)) || info.SHA256 != hex.EncodeToString(digest[:]) {
				t.Fatal("wrong delivery information", info)
			}
			data := read(t, patch)
			if tc.target == bundle.Windows {
				oldImg, err := readImage(ctx, old, tc.target)
				must(t, err)
				old = zstdImage(t, oldImg.raw)
			}
			again := filepath.Join(t.TempDir(), "repeat.yyd")
			repeated, err := GenerateContent(ctx, tc.target, from, old, next, again)
			must(t, err)
			if repeated != info || !bytes.Equal(data, read(t, again)) {
				t.Fatal("patch changed between runs or installer containers")
			}
			dir := baseDir(t, old, tc.target, from)
			dest := filepath.Join(t.TempDir(), "app.tar")
			apply := func(ctx context.Context, size int64, method string) error {
				return ApplyContent(ctx, tc.target, from, dir, patch, dest, size, method)
			}
			must(t, apply(ctx, info.Size, tc.method))
			if !bytes.Equal(img.raw, read(t, dest)) {
				t.Fatal("output differs")
			}
			if apply(ctx, info.Size, tc.method) == nil || !bytes.Equal(img.raw, read(t, dest)) {
				t.Fatal("overwrote existing destination")
			}
			must(t, os.Remove(dest))
			reject := func(ctx context.Context, size int64, method string) error {
				t.Helper()
				err := apply(ctx, size, method)
				if err == nil {
					t.Fatal("accepted invalid content")
				}
				files, e := os.ReadDir(filepath.Dir(dest))
				if e != nil || len(files) != 0 {
					t.Fatal("leaked output or dictionary", files, e)
				}
				return err
			}
			canceled, stop := context.WithCancel(ctx)
			stop()
			if !errors.Is(reject(canceled, info.Size, tc.method), context.Canceled) {
				t.Fatal("ignored cancellation")
			}
			reject(ctx, info.Size-512, tc.method)
			reject(ctx, info.Size, map[string]string{"add": "copy", "copy": "add"}[tc.method])
			for _, idx := range []int{0, 8, 40, 72, 76, len(data) - 1} {
				data[idx] ^= 1
				must(t, os.WriteFile(patch, data, 0600))
				reject(ctx, info.Size, tc.method)
				data[idx] ^= 1
			}
			for _, body := range [][]byte{data[:len(data)-1], append(bytes.Clone(data), 0)} {
				must(t, os.WriteFile(patch, body, 0600))
				reject(ctx, info.Size, tc.method)
			}
			must(t, os.WriteFile(patch, data, 0600))
			must(t, os.WriteFile(filepath.Join(dir, bundle.EntryPoint(tc.target)), []byte("tampered"), 0600))
			reject(ctx, info.Size, tc.method)
		})
	}
}

func zstdImage(t *testing.T, raw []byte) string {
	t.Helper()
	z, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	must(t, err)
	body := z.EncodeAll(raw, nil)
	must(t, z.Close())
	data := binary.LittleEndian.AppendUint32([]byte("MZYouYuWinZstd1\n"), uint32(len(body)))
	data = binary.LittleEndian.AppendUint32(data, uint32(len(raw)))
	data = append(data, body...)
	path := filepath.Join(t.TempDir(), "setup.exe")
	must(t, os.WriteFile(path, data, 0600))
	return path
}

func TestAdditionBoundaries(t *testing.T) {
	for _, invalid := range [][]byte{nil, {0}, {0, 0}, {3}, {0, 1}, {1}, binary.AppendUvarint(nil, ^uint64(0))} {
		if err := addChanges(bufio.NewReader(bytes.NewReader(invalid)), make([]byte, 2)); err == nil {
			t.Fatalf("accepted %x", invalid)
		}
	}
}
