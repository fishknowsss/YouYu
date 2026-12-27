package delta

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, target, version string) string {
	t.Helper()
	dir := t.TempDir()
	product := bundle.Product{Schema: 2, Target: target, Version: version, Name: "YouYu", Core: strings.Repeat("a", 64), Source: strings.Repeat("b", 64)}
	metadata, err := json.Marshal(product)
	must(t, err)
	root := bundle.ResourceDir(target) + "/"
	files := map[string][]byte{root + "YouYu.json": metadata}
	for _, name := range []string{"Mihomo-source.json", "traffic-api-url.txt", "web/index.html", "web/assets/pet.json", "web/assets/a.js", "web/assets/a.css", "web/assets/main-spritesheet-a.webp", "web/assets/extra-spritesheet-a.webp", "YouYu-LICENSE.txt", "Mihomo-LICENSE.txt", "THIRD-PARTY-NOTICES.txt"} {
		files[root+name] = []byte(name)
	}
	if target == bundle.Mac {
		for _, name := range []string{"Contents/Info.plist", "Contents/_CodeSignature/CodeResources", "Contents/Library/LaunchServices/studio.youyu.mac.tunnel", "Contents/Resources/AppIcon.icns", "Contents/Resources/youyu-platform", root + "mihomo"} {
			files[name] = []byte(name)
		}
	} else {
		files[root+"mihomo.exe"] = []byte("core")
	}
	data := make([]byte, 256<<10)
	rng := rand.NewChaCha8([32]byte{1})
	_, err = rng.Read(data)
	must(t, err)
	if version == "2.4.6" {
		data = append(append([]byte("new version"), data[4000:]...), data[:4000]...)
	}
	if version == "2.4.7" {
		for i := 0; i < len(data); i += 11 {
			data[i]++
		}
	}
	files[bundle.EntryPoint(target)] = data
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		must(t, os.MkdirAll(filepath.Dir(path), 0700))
		must(t, os.WriteFile(path, body, 0600))
	}
	var buf bytes.Buffer
	if target == bundle.Windows {
		buf.WriteString("MZ" + version)
	}
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	must(t, err)
	must(t, bundle.InstalledTar(dir, target, version, gz))
	must(t, gz.Close())
	if target == bundle.Windows {
		buf.WriteString("installer trailer")
	}
	path := filepath.Join(t.TempDir(), "update")
	must(t, os.WriteFile(path, buf.Bytes(), 0600))
	return path
}

func baseDir(t *testing.T, path, target, from string) string {
	t.Helper()
	dir := t.TempDir()
	img, err := readImage(t.Context(), path, target)
	must(t, err)
	must(t, bundle.ExtractTar(t.Context(), bytes.NewReader(img.raw), dir, target, from))
	return dir
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return data
}

func TestRoundTrip(t *testing.T) {
	for _, target := range []string{bundle.Mac, bundle.Windows} {
		t.Run(target, func(t *testing.T) {
			const from = "2.4.5"
			old, next := fixture(t, target, from), fixture(t, target, "2.4.6")
			want := read(t, next)
			ctx := t.Context()
			dir := baseDir(t, old, target, from)
			patch := filepath.Join(t.TempDir(), "update.delta")
			must(t, Generate(ctx, target, from, old, next, patch))
			data := read(t, patch)
			if len(data) >= len(want) {
				t.Fatal("ignored reusable content")
			}
			again := filepath.Join(t.TempDir(), "repeat.delta")
			must(t, Generate(ctx, target, from, old, next, again))
			if !bytes.Equal(data, read(t, again)) {
				t.Fatal("patch changed between runs")
			}
			meta := ".DS_Store"
			if target == bundle.Windows {
				meta = "Desktop.INI"
			}
			must(t, os.WriteFile(filepath.Join(dir, meta), []byte("ignored"), 0600))
			if _, err := bundle.Inventory(dir, target); err == nil {
				t.Fatal("installer policy changed")
			}
			dest := filepath.Join(t.TempDir(), "update")
			size := int64(len(want))
			must(t, Apply(ctx, target, from, dir, patch, dest, size))
			if !bytes.Equal(read(t, dest), want) {
				t.Fatal("output differs")
			}
			if err := Apply(ctx, target, from, dir, patch, dest, size); err == nil || !bytes.Equal(read(t, dest), want) {
				t.Fatal("overwrote existing destination")
			}
			must(t, os.Remove(dest))
			reject := func(ctx context.Context, from string, n int64) error {
				t.Helper()
				err := Apply(ctx, target, from, dir, patch, dest, n)
				if err == nil {
					t.Fatal("accepted invalid input")
				}
				entries, e := os.ReadDir(filepath.Dir(dest))
				if e != nil || len(entries) != 0 {
					t.Fatalf("leaked output or dictionary: %v %v", entries, e)
				}
				return err
			}
			reject(ctx, "2.4.3", size)
			reject(ctx, from, size-1)
			reject(ctx, from, size+1)
			canceled, stop := context.WithCancel(ctx)
			stop()
			if !errors.Is(reject(canceled, from, size), context.Canceled) {
				t.Fatal("ignored cancellation")
			}
			for _, idx := range []int{0, 12, 46, len(data) - 1} {
				data[idx] ^= 1
				must(t, os.WriteFile(patch, data, 0600))
				reject(ctx, from, size)
				data[idx] ^= 1
			}
			must(t, os.WriteFile(patch, data[:len(data)-1], 0600))
			reject(ctx, from, size)
			must(t, os.WriteFile(patch, data, 0600))
			extra := filepath.Join(dir, "personal.txt")
			must(t, os.WriteFile(extra, []byte("unrelated"), 0600))
			reject(ctx, from, size)
			must(t, os.Remove(extra))
			must(t, os.WriteFile(filepath.Join(dir, bundle.EntryPoint(target)), []byte("tampered"), 0600))
			reject(ctx, from, size)
		})
	}
}

func TestInstructionsCannotReadOutsideBase(t *testing.T) {
	for _, invalid := range [][]byte{
		{0}, {8, 0}, {4, 42}, {3, 1}, {3, 4}, {3, 0, 3, 2}, {3, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01},
		binary.AppendUvarint(nil, ^uint64(0)),
	} {
		src := bufio.NewReader(bytes.NewReader(invalid))
		if replay(src, &limitedWriter{t.Context(), io.Discard, 2}, strings.NewReader("ab"), 2, false) == nil {
			t.Fatalf("accepted %x", invalid)
		}
	}
}

// TestPublishedDelta also accepts a patch created on another OS.
func TestPublishedDelta(t *testing.T) {
	old, next := os.Getenv("YOUYU_DELTA_OLD"), os.Getenv("YOUYU_DELTA_NEW")
	from, target := os.Getenv("YOUYU_DELTA_FROM"), os.Getenv("YOUYU_DELTA_TARGET")
	patch := os.Getenv("YOUYU_DELTA_PATCH")
	if old == "" && next == "" && from == "" && target == "" && patch == "" {
		t.Skip("requires two isolated public release assets")
	}
	dir := baseDir(t, old, target, from)
	if patch == "" {
		patch = filepath.Join(t.TempDir(), "update.delta")
		must(t, Generate(t.Context(), target, from, old, next, patch))
	}
	pi, err := os.Stat(patch)
	must(t, err)
	dest := filepath.Join(t.TempDir(), "update")
	want, err := os.Stat(next)
	must(t, err)
	now := time.Now()
	must(t, Apply(t.Context(), target, from, dir, patch, dest, want.Size()))
	elapsed := time.Since(now)
	if !bytes.Equal(read(t, next), read(t, dest)) {
		t.Fatal("reconstructed file differs from public release")
	}
	t.Logf("%s from %s: %d patch bytes, %d full bytes, byte-identical in %v", target, from, pi.Size(), want.Size(), elapsed)
}
