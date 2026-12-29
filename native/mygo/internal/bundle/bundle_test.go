package bundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProductVersion(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

func buildSyntheticBundleArchive(t *testing.T, target, version string, extra map[string][]byte, omit ...string) []byte {
	t.Helper()
	prefix := ResourceDir(target) + "/"
	productJSON, err := json.Marshal(Product{
		Schema:  2,
		Name:    "YouYu",
		Version: version,
		Target:  target,
		Core:    strings.Repeat("a", 64),
		Source:  strings.Repeat("b", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		EntryPoint(target):                               []byte("entry"),
		coreName(target):                                 []byte("core"),
		prefix + "YouYu.json":                            productJSON,
		prefix + "traffic-api-url.txt":                   []byte("https://example.invalid\n"),
		prefix + "Mihomo-source.json":                    []byte("{}\n"),
		prefix + "web/index.html":                        []byte("<!doctype html>\n"),
		prefix + "web/assets/pet.json":                   []byte("{}\n"),
		prefix + "web/assets/index-abc.js":               []byte("console.log(1)\n"),
		prefix + "web/assets/index-abc.css":              []byte("body{}\n"),
		prefix + "web/assets/main-spritesheet-abc.webp":  []byte("webp"),
		prefix + "web/assets/extra-spritesheet-abc.webp": []byte("webp"),
		prefix + "YouYu-LICENSE.txt":                     []byte("GPL-3.0-only\n"),
		prefix + "Mihomo-LICENSE.txt":                    []byte("GPL-3.0-only\n"),
		prefix + "THIRD-PARTY-NOTICES.txt":               []byte("notices\n"),
	}
	if target == Mac {
		for _, name := range macFiles {
			files[name] = []byte("mac")
		}
	}
	for _, name := range omit {
		delete(files, name)
	}
	for name, content := range extra {
		files[name] = content
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		tarName := name
		if target == Mac {
			tarName = "YouYu.app/" + name
		}
		if err := tw.WriteHeader(&tar.Header{Name: tarName, Typeflag: tar.TypeReg, Mode: 0644, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractLicenseForwardCompat(t *testing.T) {
	t.Parallel()
	const version = "2.1.6"
	for _, target := range []string{Mac, Windows} {
		prefix := ResourceDir(target) + "/"
		t.Run(target+"/accept", func(t *testing.T) {
			cases := []struct {
				name  string
				extra map[string][]byte
			}{
				{
					name: "with_legacy_liquid_glass_license",
					extra: map[string][]byte{
						prefix + "Go-LICENSE.txt":              []byte("BSD\n"),
						prefix + "yaml.v3-LICENSE.txt":         []byte("MIT\n"),
						prefix + "Liquid-Glass-UI-LICENSE.txt": []byte("compat notice\n"),
					},
				},
				{
					name:  "without_optional_or_liquid_glass_license",
					extra: nil,
				},
				{
					name: "with_future_dependency_licenses",
					extra: map[string][]byte{
						prefix + "future.dep_2-LICENSE.txt": []byte("Apache-2.0\n"),
					},
				},
				{
					name: "with_woff2_fonts_and_ofl_license",
					extra: map[string][]byte{
						prefix + "web/assets/InterVariable-abc123.woff2": []byte("wOF2"),
						prefix + "web/assets/YouYuSansSC-def456.woff2":   []byte("wOF2"),
						prefix + "Fonts-OFL-LICENSE.txt":                 []byte("SIL OFL 1.1\n"),
					},
				},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					archive := buildSyntheticBundleArchive(t, target, version, tc.extra)
					stage := filepath.Join(t.TempDir(), "stage")
					if err := os.Mkdir(stage, 0700); err != nil {
						t.Fatal(err)
					}
					if err := Extract(t.Context(), bytes.NewReader(archive), stage, target, version); err != nil {
						t.Fatalf("Extract failed for %s: %v", tc.name, err)
					}
					if _, err := Inventory(stage, target); err != nil {
						t.Fatalf("Inventory failed for %s: %v", tc.name, err)
					}
				})
			}
		})

		t.Run(target+"/reject", func(t *testing.T) {
			for _, missing := range []string{
				prefix + "YouYu-LICENSE.txt",
				prefix + "Mihomo-LICENSE.txt",
				prefix + "THIRD-PARTY-NOTICES.txt",
			} {
				archive := buildSyntheticBundleArchive(t, target, version, nil, missing)
				stage := filepath.Join(t.TempDir(), "stage")
				if err := os.Mkdir(stage, 0700); err != nil {
					t.Fatal(err)
				}
				if Extract(t.Context(), bytes.NewReader(archive), stage, target, version) == nil {
					t.Fatalf("accepted archive missing core license %s", missing)
				}
			}

			disallowed := []struct {
				path    string
				content []byte
			}{
				{prefix + "default-subscription.txt", []byte("sub\n")},
				{prefix + "extra.txt", []byte("bad\n")},
				{prefix + "-LICENSE.txt", []byte("bad\n")},
				{prefix + "sub/dep-LICENSE.txt", []byte("bad\n")},
				{prefix + "dep-LICENSE.txt.bak", []byte("bad\n")},
				{"outside-LICENSE.txt", []byte("bad\n")},
				{prefix + "empty-LICENSE.txt", nil},
				{prefix + "web/assets/Inter.Variable.woff2", []byte("wOF2")},
				{prefix + "web/assets/sub/InterVariable.woff2", []byte("wOF2")},
				{prefix + "web/assets/InterVariable.ttf", []byte("ttf")},
			}
			for _, tc := range disallowed {
				archive := buildSyntheticBundleArchive(t, target, version, map[string][]byte{tc.path: tc.content})
				stage := filepath.Join(t.TempDir(), "stage")
				if err := os.Mkdir(stage, 0700); err != nil {
					t.Fatal(err)
				}
				if Extract(t.Context(), bytes.NewReader(archive), stage, target, version) == nil {
					t.Fatalf("accepted disallowed entry %s", tc.path)
				}
			}
		})
	}
}

func TestLegacyMacRequiredPayload(t *testing.T) {
	t.Parallel()
	src := os.Getenv("YOUYU_TEST_APP_DIR")
	if src == "" || runtime.GOOS != "darwin" {
		t.Skip("run via npm run test:payload after a macOS native build")
	}
	product, err := Inspect(src, Mac, "")
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := PackLevel(src, Mac, product.Version, gzip.BestSpeed, &archive); err != nil {
		t.Fatal(err)
	}
	// Exact required(Mac) set enforced by 2.0.0-2.1.1 macOS in-app updaters.
	legacyRequired := map[string]bool{
		"Contents/MacOS/YouYu":                                    true,
		"Contents/Resources/mihomo":                               true,
		"Contents/Resources/YouYu.json":                           true,
		"Contents/Resources/traffic-api-url.txt":                  true,
		"Contents/Resources/Mihomo-source.json":                   true,
		"Contents/Resources/web/index.html":                       true,
		"Contents/Resources/web/assets/pet.json":                  true,
		"Contents/Resources/YouYu-LICENSE.txt":                    true,
		"Contents/Resources/Go-LICENSE.txt":                       true,
		"Contents/Resources/mygo-LICENSE.txt":                     true,
		"Contents/Resources/purego-LICENSE.txt":                   true,
		"Contents/Resources/image-LICENSE.txt":                    true,
		"Contents/Resources/net-LICENSE.txt":                      true,
		"Contents/Resources/sys-LICENSE.txt":                      true,
		"Contents/Resources/text-LICENSE.txt":                     true,
		"Contents/Resources/yaml.v3-LICENSE.txt":                  true,
		"Contents/Resources/Mihomo-LICENSE.txt":                   true,
		"Contents/Resources/Liquid-Glass-UI-LICENSE.txt":          true,
		"Contents/Resources/THIRD-PARTY-NOTICES.txt":              true,
		"Contents/Info.plist":                                     true,
		"Contents/_CodeSignature/CodeResources":                   true,
		"Contents/Library/LaunchServices/studio.youyu.mac.tunnel": true,
		"Contents/Resources/AppIcon.icns":                         true,
		"Contents/Resources/youyu-platform":                       true,
	}
	gz, err := gzip.NewReader(&archive)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		rel, ok := strings.CutPrefix(h.Name, "YouYu.app/")
		if !ok {
			t.Fatalf("unexpected tar prefix: %s", h.Name)
		}
		if h.Typeflag != tar.TypeReg || h.Size <= 0 {
			t.Fatalf("invalid tar entry %s: type=%d size=%d", rel, h.Typeflag, h.Size)
		}
		if legacyRequired[rel] {
			delete(legacyRequired, rel)
			continue
		}
		if rel == "Contents/CodeResources" {
			continue
		}
		web, ok := strings.CutPrefix(rel, "Contents/Resources/")
		if !ok || !webFile.MatchString(web) {
			t.Fatalf("entry %s would be rejected by 2.0.0-2.1.1 Mac updater", rel)
		}
	}
	if len(legacyRequired) > 0 {
		t.Fatalf("payload missing legacy 2.0.0-2.1.1 required Mac files: %v", legacyRequired)
	}
}

func TestIsolatedProductRoundTrip(t *testing.T) {
	t.Parallel()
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
	if err = PackLevel(src, target, product.Version, gzip.BestSpeed, archive); err != nil {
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
	if target == Windows {
		allow := WindowsRemovalFilter()
		if err := fs.WalkDir(os.DirFS(dest), ".", func(name string, entry fs.DirEntry, err error) error {
			if err == nil && name != "." && !allow(name, entry.IsDir()) {
				t.Errorf("Windows installer ships a path the uninstaller cannot retire: %s", name)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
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
