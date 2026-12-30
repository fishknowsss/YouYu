package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

// Use the actual distribution files on a tag. Validate exercises the same
// replacement and rollback path using disposable media from its native build.
func TestMacDistribution(t *testing.T) {
	if os.Getenv("YOUYU_PREVIOUS_VERSION") != "" {
		t.Run("same", func(t *testing.T) { macDistribution(t, "") })
		t.Run("upgrade", func(t *testing.T) { macDistribution(t, os.Getenv("YOUYU_PREVIOUS_VERSION")) })
		return
	}
	macDistribution(t, "")
}

func macDistribution(t *testing.T, previous string) {
	dist, distribution := os.LookupEnv("YOUYU_TEST_MAC_DIST")
	src := os.Getenv("YOUYU_TEST_APP_DIR")
	if !distribution && src == "" {
		t.Skip("requires a native build or distribution")
	}
	root, err := os.MkdirTemp("/tmp", "yy-media-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) {
		t.Helper()
		if out, e := exec.CommandContext(t.Context(), name, args...).CombinedOutput(); e != nil {
			t.Fatalf("%s: %v %.500s", name, e, out)
		}
	}
	version := os.Getenv("YOUYU_TEST_MAC_VERSION")
	if distribution {
		if !filepath.IsAbs(dist) || !bundle.DesktopVersion(version) {
			t.Fatal("missing release directory or version")
		}
	} else {
		meta, e := bundle.Inventory(src, bundle.Mac)
		if e != nil {
			t.Fatal(e)
		}
		dist, version = root, meta.Version
	}
	base := filepath.Join(dist, "YouYu-"+version+"-arm64")
	dmg, archive := base+".dmg", base+"-update.tar.gz"
	if distribution {
		run("/usr/bin/codesign", "--verify", "--strict", dmg)
		checkAdHoc(t, dmg)
	} else {
		stage := filepath.Join(root, "stage")
		run("/usr/bin/ditto", src, filepath.Join(stage, "YouYu.app"))
		run("/usr/bin/hdiutil", "create", "-srcfolder", stage, "-nospotlight", "-format", "UDZO", dmg)
		f, e := os.Create(archive)
		if e != nil {
			t.Fatal(e)
		}
		err = bundle.PackLevel(src, bundle.Mac, version, gzip.BestSpeed, f)
		if e = f.Close(); e != nil || err != nil {
			t.Fatal(err, e)
		}
	}
	mount := filepath.Join(root, "volume")
	attach := func(image string) ([]byte, error) {
		// With -verbose, diskimages-helper keeps stderr open until detach. A pipe would deadlock Wait.
		log, err := os.CreateTemp(root, "attach-")
		if err != nil {
			t.Fatal(err)
		}
		defer log.Close()
		cmd := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "attach", "-verbose", "-readonly",
			"-nobrowse", "-noautoopen", "-mountpoint", mount, image)
		cmd.Stdout, cmd.Stderr = log, log
		if err := cmd.Run(); err != nil {
			out, readErr := os.ReadFile(log.Name())
			if readErr != nil {
				t.Fatal(err, readErr)
			}
			return out, err
		}
		return nil, nil
	}
	if out, err := attach(dmg); err != nil {
		// DiskImages locks the image file. Retrying the same inode can hit the same writer.
		if !imageLockConflict(out) {
			t.Fatalf("attach: %v %s", err, out[max(0, len(out)-500):])
		}
		t.Log("disk image locked (EAGAIN), mounting a byte-checked private copy")
		copyPath := filepath.Join(root, "isolated.dmg")
		run("/bin/cp", dmg, copyPath)
		run("/usr/bin/cmp", dmg, copyPath)
		if out, err := attach(copyPath); err != nil {
			t.Fatalf("attach private copy: %v %s", err, out[max(0, len(out)-500):])
		}
	}
	defer run("/usr/bin/hdiutil", "detach", mount)
	fromImage := filepath.Join(mount, "YouYu.app")
	app := filepath.Join(root, "YouYu.app")
	entry := filepath.Join(app, bundle.EntryPoint(bundle.Mac))
	run("/usr/bin/ditto", fromImage, app)
	checkApp := func() {
		t.Helper()
		run("/usr/bin/codesign", "--verify", "--strict", "--deep", app)
		if _, err := bundle.Inspect(app, bundle.Mac, version); err != nil {
			t.Fatal(err)
		}
		if distribution {
			for _, name := range []string{"", "Contents/Resources/mihomo", "Contents/Resources/youyu-platform", "Contents/Library/LaunchServices/studio.youyu.mac.tunnel"} {
				checkAdHoc(t, filepath.Join(app, name))
			}
		}
	}
	checkApp()
	if distribution {
		helper := filepath.Join(app, "Contents/Library/LaunchServices", tunnelName)
		run(helper, "--check-core")
		platform := filepath.Join(app, "Contents/Resources/youyu-platform")
		for bin, arg := range map[string]string{helper: "--check-config", platform: "verify-restore"} {
			if cmd := exec.CommandContext(t.Context(), bin, arg); cmd.Run() == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
				t.Fatalf("release should reject %s", arg)
			}
		}
		raw, e := os.ReadFile(helper)
		if e != nil {
			t.Fatal(e)
		}
		testTunnelStaging(t, raw)
	}
	// Keep both the GUI and the single-instance socket away from the user's
	// profile. A temporary HOME alone does not isolate Core Foundation.
	home := filepath.Join(root, "home")
	for _, key := range []string{"HOME", "CFFIXED_USER_HOME", "TMPDIR", "XDG_RUNTIME_DIR"} {
		t.Setenv(key, home)
	}
	data := filepath.Join(home, "Library", "Application Support", "YouYu", "v2")
	if err := os.MkdirAll(filepath.Dir(data), 0700); err != nil {
		t.Fatal(err)
	}
	initial := version
	if previous != "" {
		if !distribution || previous == version || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
			t.Fatal("requires isolated previous release")
		}
		if err := os.Rename(app, filepath.Join(root, "target.app")); err != nil {
			t.Fatal(err)
		}
		run("/usr/bin/ditto", os.Getenv("YOUYU_PREVIOUS_BUNDLE"), app)
		run("/usr/bin/codesign", "--verify", "--strict", "--deep", app)
		if _, err := bundle.Inspect(app, bundle.Mac, previous); err != nil {
			t.Fatal(err)
		}
		initial = previous
	}
	if err := install.Launch(t.Context(), entry, initial); err != nil {
		t.Fatal("disk image app", err)
	}
	for i := range 3 {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		started := time.Now()
		err := exec.CommandContext(ctx, entry).Run()
		cancel()
		if err != nil {
			quitTestApp(t, "studio.youyu.mac", entry)
			t.Fatal("isolated second launch", err)
		}
		t.Logf("Mac second launch %d confirmed in %dms", i+1, time.Since(started).Milliseconds())
	}
	quitTestApp(t, "studio.youyu.mac", entry)
	prior, err := os.Stat(entry)
	if err != nil {
		t.Fatal(err)
	}
	plan := install.Plan{Destination: app, Target: bundle.Mac, Version: version, Activate: install.Launch}
	apply := func() error {
		f, e := os.Open(archive)
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		return plan.Apply(t.Context(), f)
	}
	// Make this candidate's profile unusable. Failure must restore the
	// original file, even though both media carry the same release number.
	if err := os.Rename(data, data+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := apply(); err == nil || err.Error() != "新版未完成启动" {
		t.Fatal("expected failed GUI launch", err)
	}
	if got, err := os.Stat(entry); err != nil || !os.SameFile(prior, got) {
		t.Fatal("rollback did not restore the original app", err)
	}
	if b, err := os.ReadFile(data); err != nil || string(b) != "preserve" {
		t.Fatal("rollback modified profile", err)
	}
	if previous != "" {
		if _, err := bundle.Inspect(app, bundle.Mac, previous); err != nil {
			t.Fatal(err)
		}
		t.Log("restored", previous, "after failed launch of", version)
	}
	if err := os.Remove(data); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(data+".saved", data); err != nil {
		t.Fatal(err)
	}
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	quitTestApp(t, "studio.youyu.mac", entry)
	if got, err := os.Stat(entry); err != nil || os.SameFile(prior, got) {
		t.Fatal("archive did not replace the original app", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".YouYu.app.previous")); !os.IsNotExist(err) {
		t.Fatal("backup not retired after successful launch", err)
	}
	checkApp()
	run("/usr/bin/cmp", filepath.Join(fromImage, bundle.EntryPoint(bundle.Mac)), entry)
	t.Logf("macOS %s image launch, failed launch rollback and archive replacement passed (distribution=%t)", version, distribution)
}

func imageLockConflict(out []byte) bool {
	status := fmt.Sprintf("DIHLDiskImageAttach() returned %d", syscall.EAGAIN)
	for line := range bytes.Lines(out) {
		switch string(bytes.TrimSpace(line)) {
		case status, "hdiutil: attach failed - Resource temporarily unavailable":
			return true
		}
	}
	return false
}

func checkAdHoc(t *testing.T, path string) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "/usr/bin/codesign", "-d", "--verbose=4", path).CombinedOutput()
	if err != nil || !bytes.Contains(out, []byte("Signature=adhoc\n")) || bytes.Contains(out, []byte("Authority=")) {
		t.Fatalf("expected ad-hoc signature on %s: %v %.600s", filepath.Base(path), err, out)
	}
}
