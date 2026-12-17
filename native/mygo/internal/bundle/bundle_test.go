package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestProductVersion(t *testing.T) {
	for _, v := range []string{"", "2.00.1", "1.0", "1.0.0-beta", "-1.2.3", "2.0.65536", "../../../", "v2.0.1", "0.0.0"} {
		if ValidVersion(v) {
			t.Fatal(v)
		}
	}
	if !Newer("2.0.10", "2.0.9") || Newer("2.0.0", "2.0.0") || Newer("1.8.21", "2.0.0") || Newer("3.0.0", "bad") {
		t.Fatal("version ordering")
	}
}
func TestUntrustedEntries(t *testing.T) {
	for _, tc := range []struct {
		n    string
		kind byte
	}{
		{"../escape", tar.TypeReg}, {"/temp", tar.TypeReg}, {"resources/../YouYu.exe", tar.TypeReg}, {"C:/escape", tar.TypeReg}, {`..\escape`, tar.TypeReg}, {"resources/default-subscription.txt", tar.TypeReg}, {"resources/mihomo-2.exe", tar.TypeReg}, {"resources/web/assets/unknown.exe", tar.TypeReg}, {"YouYu.exe", tar.TypeSymlink}, {"YouYu.exe", tar.TypeLink}, {"resources/web/assets/index.js:payload", tar.TypeReg}, {"resources/web/assets/test.js.", tar.TypeReg},
	} {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		h := &tar.Header{Name: tc.n, Typeflag: tc.kind, Mode: 0755, Size: 1}
		if tc.kind != tar.TypeReg {
			h.Size = 0
			h.Linkname = "../escape"
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size == 1 {
			if _, err := tw.Write([]byte("x")); err != nil {
				t.Fatal(err)
			}
		}
		if err := errors.Join(tw.Close(), gz.Close()); err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		stage := filepath.Join(root, "stage")
		if err := os.Mkdir(stage, 0700); err != nil {
			t.Fatal(err)
		}
		if Extract(t.Context(), &buf, stage, Windows, "2.0.0") == nil {
			t.Fatal("accepted", tc)
		}
		if files, _ := os.ReadDir(stage); len(files) != 0 {
			t.Fatal("wrote disallowed entry", tc)
		}
		if _, err := os.Stat(filepath.Join(root, "escape")); !os.IsNotExist(err) {
			t.Fatal("extraction escaped")
		}
	}
}
func TestIsolatedProductRoundTrip(t *testing.T) {
	src := os.Getenv("YOUYU_TEST_APP_DIR")
	if src == "" {
		t.Skip("run via npm run test:payload after a native build")
	}
	target := Windows
	if runtime.GOOS == "darwin" {
		target = Mac
	}
	product, err := Inspect(src, target, "")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dest := filepath.Join(root, "product")
	if err = os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	archive, err := os.CreateTemp(root, "payload-*.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if err = Pack(src, target, product.Version, archive); err != nil {
		t.Fatal(err)
	}
	size, err := archive.Seek(0, io.SeekCurrent)
	if err != nil || size <= 0 || size > MaxDownload {
		t.Fatal(size, err)
	}
	t.Logf("isolated %s application archive %d bytes (not an installer)", target, size)
	read := func() io.Reader { return io.NewSectionReader(archive, 0, size) }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(Extract(ctx, read(), dest, target, product.Version), context.Canceled) {
		t.Fatal("ignored cancellation")
	}
	if err = Extract(t.Context(), read(), dest, target, product.Version); err != nil {
		t.Fatal(err)
	}
	if _, err = Inspect(dest, target, "9.9.9"); err == nil {
		t.Fatal("wrong product version accepted")
	}
	if Extract(t.Context(), read(), dest, target, product.Version) == nil {
		t.Fatal("overwrote non-empty destination")
	}
	for _, n := range []string{"node.exe", "resources/default-subscription.txt", "resources/mihomo-copy.exe"} {
		extra := filepath.Join(dest, n)
		if err = os.MkdirAll(filepath.Dir(extra), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(extra, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = Inspect(dest, target, product.Version); err == nil {
			t.Fatal(n)
		}
		if err = os.Remove(extra); err != nil {
			t.Fatal(err)
		}
	}
	core := filepath.Join(dest, coreName(target))
	if err = os.WriteFile(core, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Inspect(dest, target, product.Version); err == nil {
		t.Fatal("tampered core")
	}
}
