package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

const macFixture = "YOUYU_MAC_INSTALL_TEST"

func TestMacUpdateWorkerReportsFailure(t *testing.T) {
	if os.Getenv("YOUYU_TEST_INVALID_UPDATE") == "1" {
		runPlatformHelper([]string{install.ApplyArgument, "{}"})
		return
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestMacUpdateWorkerReportsFailure$")
	cmd.Env = append(os.Environ(), "YOUYU_TEST_INVALID_UPDATE=1")
	out, err := cmd.Output()
	if err == nil || !bytes.HasPrefix(out, []byte("error ")) || bytes.Count(out, []byte("\n")) != 1 || bytes.Contains(out, []byte("/")) {
		t.Fatalf("unexpected update worker reply %q (%v)", out, err)
	}
}

// This driver exists only in the test binary. A temporary signed app runs the
// production parent/worker/renderer handshake with a private HOME and key.
func TestMain(m *testing.M) {
	root := os.Getenv(macFixture)
	if root == "" {
		os.Exit(m.Run())
	}
	dir, err := currentApp()
	if err != nil || dir != filepath.Join(root, "YouYu.app") || os.Getenv("HOME") != filepath.Join(root, "home") {
		os.Exit(10)
	}
	config, err := os.UserConfigDir()
	if err != nil || config != filepath.Join(root, "home", "Library", "Application Support") || os.Getenv("CFFIXED_USER_HOME") != os.Getenv("HOME") {
		os.Exit(20)
	}
	product, err := bundle.Inventory(dir, bundle.Mac)
	if err != nil {
		os.Exit(11)
	}
	productVersion, mihomoDigest = product.Version, product.Core
	updatePublicKey = os.Getenv("YOUYU_TEST_UPDATE_KEY")
	mark := func(name string) {
		if os.WriteFile(filepath.Join(root, name), []byte(productVersion), 0600) != nil {
			os.Exit(12)
		}
	}
	switch {
	case len(os.Args) == 1:
		mark("restored")
	case len(os.Args) == 3 && os.Args[1] == "--stage-fixture":
		var r update.Release
		if json.Unmarshal([]byte(os.Args[2]), &r) != nil {
			os.Exit(13)
		}
		file := &update.File{Path: filepath.Join(root, "checked.tar.gz")}
		if len(r.Deltas) == 1 {
			file.Path, file.Content = filepath.Join(root, "checked.tar"), &r.Deltas[0]
		}
		pending, e := stageUpdate(context.Background(), file, r)
		if e != nil {
			os.Exit(14)
		}
		if pending.Commit() != nil {
			os.Exit(15)
		}
	case len(os.Args) == 3 && os.Args[1] == install.ApplyArgument:
		if !runPlatformHelper(os.Args[1:]) {
			os.Exit(16)
		}
		// The real candidate has acknowledged a mounted React window and
		// the worker must have discarded the backup before we report success.
		got, e := bundle.Inventory(dir, bundle.Mac)
		if e != nil || !bundle.Newer(got.Version, productVersion) {
			os.Exit(17)
		}
		if _, e = os.Stat(filepath.Join(root, ".YouYu.app.previous")); !os.IsNotExist(e) {
			os.Exit(18)
		}
		productVersion = got.Version
		mark("mounted")
	default:
		os.Exit(19)
	}
	os.Exit(0)
}

func TestMacInstallLifecycle(t *testing.T) {
	src := os.Getenv("YOUYU_TEST_APP_DIR")
	if src == "" {
		t.Skip("requires a native development app")
	}
	product, err := bundle.Inventory(src, bundle.Mac)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// HOME alone does not isolate the application socket. Keep it short enough
	// that neither the current launch nor a rollback can fall back to /tmp.
	runtimeDir, err := os.MkdirTemp("/tmp", "yy-update-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(runtimeDir)
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	installed := filepath.Join(root, "YouYu.app")
	entry := filepath.Join(installed, bundle.EntryPoint(bundle.Mac))
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run := func(command string, args ...string) {
		t.Helper()
		if out, e := exec.CommandContext(t.Context(), command, args...).CombinedOutput(); e != nil {
			t.Fatalf("%s: %v %.300s", command, e, out)
		}
	}
	var major, minor, patch int
	if _, err = fmt.Sscanf(product.Version, "%d.%d.%d", &major, &minor, &patch); err != nil {
		t.Fatal(err)
	}
	next := fmt.Sprintf("%d.%d.%d", major, minor, patch+1)
	makeApp := func(dir, version string) {
		t.Helper()
		run("/usr/bin/ditto", src, dir)
		exe := filepath.Join(dir, bundle.EntryPoint(bundle.Mac))
		if err := os.Remove(exe); err != nil {
			t.Fatal(err)
		}
		if version == product.Version {
			run("/bin/cp", self, exe)
		} else {
			// Pack checks the Go module and refuses test executables. Build
			// the normal GUI, with only a disposable identity and version.
			flags := "-s -w -buildid= -X main.productVersion=" + version + " -X main.mihomoDigest=" + product.Core +
				" -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageVersion=" + version +
				" -X github.com/egoist/mygo.packageIdentifier=studio.youyu.mac.updatecheck"
			run("go", "build", "-trimpath", "-ldflags", flags, "-o", exe, ".")
		}
		meta := filepath.Join(dir, "Contents", "Resources", "YouYu.json")
		copy := product
		copy.Version = version
		raw, _ := json.Marshal(copy)
		if err := os.WriteFile(meta, raw, 0600); err != nil {
			t.Fatal(err)
		}
		info := filepath.Join(dir, "Contents", "Info.plist")
		for key, value := range map[string]string{"CFBundleIdentifier": "studio.youyu.mac.updatecheck", "CFBundleVersion": version, "CFBundleShortVersionString": version} {
			run("/usr/bin/plutil", "-replace", key, "-string", value, info)
		}
		run("/usr/bin/codesign", "--force", "--sign", "-", dir)
	}
	makeApp(installed, product.Version)
	candidate := filepath.Join(root, "candidate", "YouYu.app")
	makeApp(candidate, next)
	file, err := os.Create(filepath.Join(root, "checked.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	if err = bundle.PackLevel(candidate, bundle.Mac, next, gzip.BestSpeed, io.MultiWriter(file, hash)); err != nil {
		file.Close()
		t.Fatal(err)
	}
	size, err := file.Seek(0, io.SeekCurrent)
	if e := file.Close(); err != nil || e != nil {
		t.Fatal(err, e)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r := update.Release{Target: bundle.Mac, Version: next, Size: size, SHA256: hex.EncodeToString(hash.Sum(nil))}
	r.URL = "https://github.com/fishknowsss/YouYu/releases/download/v" + next + "/" + r.Filename()
	message := fmt.Appendf(nil, "YouYu Desktop Update v2\n%s\n%s\n%s\n%d\n%s\n", next, r.Target, r.URL, size, r.SHA256)
	r.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, message))
	content, err := os.Create(filepath.Join(root, "checked.tar"))
	if err != nil {
		t.Fatal(err)
	}
	hash.Reset()
	if err = bundle.InstalledTar(candidate, bundle.Mac, next, io.MultiWriter(content, hash)); err != nil {
		content.Close()
		t.Fatal(err)
	}
	rawSize, err := content.Seek(0, io.SeekCurrent)
	if e := content.Close(); err != nil || e != nil {
		t.Fatal(err, e)
	}
	raw := r
	raw.Deltas = []update.ContentDelta{signedContentFixture(r, product.Version, hex.EncodeToString(hash.Sum(nil)), rawSize, priv)}
	home := filepath.Join(root, "home")
	data := filepath.Join(home, "Library", "Application Support", "YouYu", "v2")
	if err = os.MkdirAll(filepath.Dir(data), 0700); err != nil {
		t.Fatal(err)
	}
	stage := func(release update.Release) error {
		meta, _ := json.Marshal(release)
		cmd := exec.CommandContext(t.Context(), entry, "--stage-fixture", string(meta))
		cmd.Env = append(os.Environ(), macFixture+"="+root, "HOME="+home, "CFFIXED_USER_HOME="+home, "YOUYU_TEST_UPDATE_KEY="+base64.StdEncoding.EncodeToString(pub))
		return cmd.Run()
	}
	wait := func(marker, want string) {
		t.Helper()
		for deadline := time.Now().Add(35 * time.Second); time.Now().Before(deadline); {
			if b, e := os.ReadFile(filepath.Join(root, marker)); e == nil && string(b) == want {
				run("/usr/bin/codesign", "--verify", "--deep", "--strict", installed)
				got, e := bundle.Inventory(installed, bundle.Mac)
				if e != nil || got.Version != want {
					t.Fatal("wrong installed version", got.Version, e)
				}
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("missing installation result", marker)
	}
	bad := r
	bad.Signature = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	if e, ok := stage(bad).(*exec.ExitError); !ok || e.ExitCode() != 14 {
		t.Fatal("expected metadata rejection", e)
	}
	tampered := r
	tampered.Deltas = []update.ContentDelta{signedContentFixture(r, product.Version, r.SHA256, rawSize, priv)}
	if e, ok := stage(tampered).(*exec.ExitError); !ok || e.ExitCode() != 14 {
		t.Fatal("expected tar digest rejection", e)
	}
	// Every stage, even a rejected one, must leave the installed app intact
	// until the worker authenticates all bytes and obtains explicit consent.
	if got, e := bundle.Inventory(installed, bundle.Mac); e != nil || got != product {
		t.Fatal("metadata rejection modified the installed version", e)
	}
	if err = os.WriteFile(data, []byte("preserve this file"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, release := range []update.Release{r, raw} {
		if err = stage(release); err != nil {
			t.Fatal(err)
		}
		wait("restored", product.Version)
		if err := os.Remove(filepath.Join(root, "restored")); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(data); err != nil || string(b) != "preserve this file" {
			t.Fatal("rollback modified user files")
		}
	}
	if err = os.Remove(data); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(data, "pet-position.json"), []byte(`{"Hidden":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	for i, release := range []update.Release{r, raw} {
		if i > 0 {
			if err = os.Rename(installed, filepath.Join(root, "first-install.app")); err != nil {
				t.Fatal(err)
			}
			makeApp(installed, product.Version)
		}
		if err = stage(release); err != nil {
			t.Fatal(err)
		}
		wait("mounted", next)
		quitTestApp(t, "studio.youyu.mac.updatecheck", entry)
		if err = os.Remove(filepath.Join(root, "mounted")); err != nil {
			t.Fatal(err)
		}
		t.Logf("verified signed update, rollback and successful launch, content=%t", i > 0)
	}
}

func quitTestApp(t *testing.T, identifier, entry string) {
	t.Helper()
	// Address only this temporary app. Never quit by name or by bundle ID alone.
	cmd := exec.CommandContext(t.Context(), "/usr/bin/swift", "-e", `
import AppKit
let target = URL(fileURLWithPath: CommandLine.arguments.last!).resolvingSymlinksInPath()
let matches = NSRunningApplication.runningApplications(withBundleIdentifier:CommandLine.arguments.dropLast().last!)
    .filter { $0.executableURL?.resolvingSymlinksInPath() == target }
guard matches.count == 1, let app = matches.first, app.terminate() else { exit(1) }
let until = Date().addingTimeInterval(5)
while !app.isTerminated && Date() < until { RunLoop.current.run(until: Date().addingTimeInterval(0.05)) }
if !app.isTerminated { exit(2) }
if NSWorkspace.shared.runningApplications.contains(where: {
    !$0.isTerminated && $0.executableURL?.resolvingSymlinksInPath() == target
}) { exit(3) }
`, identifier, entry)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("quit isolated app: %v %.300s", err, out)
	}
}
