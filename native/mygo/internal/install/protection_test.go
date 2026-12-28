package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func preservedFile(t *testing.T, parent string, parts ...string) string {
	t.Helper()
	matches, e := filepath.Glob(filepath.Join(append([]string{parent, "YouYu-preserved-*"}, parts...)...))
	if e != nil || len(matches) != 1 {
		t.Fatalf("expected one preserved %v, got %v (%v)", parts, matches, e)
	}
	return matches[0]
}

func installArchive(t *testing.T, version string) *bytes.Reader {
	t.Helper()
	product, err := json.Marshal(bundle.Product{Schema: 2, Name: "YouYu", Version: version, Target: bundle.Windows, Core: strings.Repeat("1", 64), Source: strings.Repeat("2", 64)})
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	gz := gzip.NewWriter(&raw)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"YouYu.exe", "resources/mihomo.exe", "resources/YouYu.json", "resources/traffic-api-url.txt", "resources/Mihomo-source.json", "resources/web/index.html", "resources/web/assets/pet.json", "resources/YouYu-LICENSE.txt", "resources/Mihomo-LICENSE.txt", "resources/THIRD-PARTY-NOTICES.txt", "resources/web/assets/index-AbCdEf01.js", "resources/web/assets/style-AbCdEf01.css", "resources/web/assets/main-spritesheet-AbCdEf01.webp", "resources/web/assets/extra-spritesheet-AbCdEf01.webp"} {
		data := []byte(version)
		if name == "resources/YouYu.json" {
			data = product
		}
		if e := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: int64(len(data))}); e != nil {
			t.Fatal(e)
		}
		if _, e := tw.Write(data); e != nil {
			t.Fatal(e)
		}
	}
	if e := errors.Join(tw.Close(), gz.Close()); e != nil {
		t.Fatal(e)
	}
	return bytes.NewReader(raw.Bytes())
}

func makeProtectedInstall(t *testing.T, dest string) {
	t.Helper()
	if e := os.Mkdir(dest, 0700); e != nil {
		t.Fatal(e)
	}
	if e := bundle.Extract(t.Context(), installArchive(t, "2.4.10"), dest, bundle.Windows, "2.4.10"); e != nil {
		t.Fatal(e)
	}
	claimInstallFixture(t, dest)
	if _, e := inspectIfPresent(dest, bundle.Windows); e != nil {
		t.Fatal(e)
	}
}

func TestInstallPreservesUnexpectedFiles(t *testing.T) {
	for _, scenario := range []string{"mixed", "late", "rollback", "replaced"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			dest := filepath.Join(root, "YouYu")
			previous := filepath.Join(root, ".YouYu.previous")
			makeProtectedInstall(t, dest)
			note := func(dir string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, "resources", "web", "assets", "credentials.js"), []byte("preserve"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "mixed" {
				note(dest)
				if _, e := inspectIfPresent(dest, bundle.Windows); e == nil {
					t.Fatal("uninstall allowed despite unknown asset")
				}
			}
			plan := Plan{Version: "2.4.11", Target: bundle.Windows, Destination: dest}
			if scenario == "replaced" {
				plan.Prepared = func() error {
					if e := os.Rename(dest, filepath.Join(root, "original")); e != nil {
						return e
					}
					makeProtectedInstall(t, dest)
					note(dest)
					return nil
				}
				plan.Restore = func(string) error { return errors.New("must not relaunch a replaced directory") }
			}
			failed := errors.New("launch refused")
			plan.Activate = func(context.Context, string, string) error {
				switch scenario {
				case "late":
					note(previous)
				case "rollback":
					note(dest)
					return failed
				case "replaced":
					t.Fatal("applied over a replacement")
				}
				return nil
			}
			e := plan.Apply(t.Context(), installArchive(t, "2.4.11"))
			wanted := "2.4.11"
			switch scenario {
			case "rollback":
				if !errors.Is(e, failed) {
					t.Fatalf("expected rollback, got %v", e)
				}
				wanted = "2.4.10"
			case "replaced":
				if e == nil || strings.Contains(e.Error(), "must not relaunch") {
					t.Fatalf("replaced directory used: %v", e)
				}
				wanted = "2.4.10"
			default:
				if e != nil {
					t.Fatal(e)
				}
			}
			if installed, err := bundle.ReadProduct(dest, bundle.Windows); err != nil || installed.Version != wanted {
				t.Fatalf("wrong restored app %v %v", installed, err)
			}
			path := filepath.Join(dest, "resources", "web", "assets", "credentials.js")
			if scenario != "replaced" {
				path = preservedFile(t, root, "YouYu", "resources", "web", "assets", "credentials.js")
			}
			if b, e := os.ReadFile(path); e != nil || string(b) != "preserve" {
				t.Fatal("user file changed", e)
			}
		})
	}
}
