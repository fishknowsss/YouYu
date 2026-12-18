package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTunnelIdentity(t *testing.T) {
	dir := t.TempDir()
	// Exercise macOS's own anonymous XPC implementation. Both directions
	// must reject the same identifier paired with the wrong code hash.
	exe := filepath.Join(dir, "peer")
	run := func(file string, args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(t.Context(), file, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %.400s", file, err, out)
		}
	}
	run("/usr/bin/clang", "-I.", "-fobjc-arc", "-O2", "-mmacosx-version-min=14", "-framework", "Foundation", "-framework", "Security", "testdata/tunnel-peer.m", "-o", exe)
	run("/usr/bin/codesign", "--force", "--sign", "-", "--options", "runtime", "--identifier", "studio.youyu.mac", exe)
	run(exe)
	// Compile but NEVER execute the administrator request.
	run("/usr/bin/osacompile", "-o", filepath.Join(dir, "auth.scpt"), "-e", requestTunnel)
	payload, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	testTunnelStaging(t, payload)
}

func testTunnelStaging(t *testing.T, payload []byte) {
	t.Helper()
	host := strings.Repeat("ab", 20)
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	for _, bad := range []string{"", host[:39], host + "0", strings.ToUpper(host), host[:39] + ";", host[:39] + "\n"} {
		if _, err := tunnelScript(bad, payload, digest); err == nil {
			t.Fatal("invalid host accepted")
		}
	}
	if _, err := tunnelScript(host, append(bytes.Clone(payload), 0), digest); err == nil {
		t.Fatal("changed helper accepted")
	}
	script, err := tunnelScript(host, payload, digest)
	if err != nil {
		t.Fatal(err)
	}
	// Run only the nonprivileged staging part, with a private destination.
	// No launchctl, system paths or administrator request can enter this test.
	_, script, ok := strings.Cut(script, "/bin/mkdir -m 700")
	if !ok {
		t.Fatal("missing staging")
	}
	script, _, ok = strings.Cut(script, "/bin/launchctl bootstrap")
	if !ok || strings.Contains(script, "launchctl") || strings.Contains(script, "/private/var") {
		t.Fatal("unsafe staging fixture")
	}
	dir := t.TempDir()
	script = "set -eu\numask 077\nlabel=" + tunnelLabel(host) + "\ndir=$PWD/$label\n/bin/mkdir -m 700" + script + "trap - EXIT\n"
	run := func(src string) error {
		// Test the real stdin transport without passing a command on argv.
		head, _, ok := strings.Cut(requestTunnel, "do shell script")
		if !ok || strings.Contains(head, "administrator") {
			t.Fatal("unsafe test script")
		}
		cmd := exec.CommandContext(t.Context(), "/usr/bin/osascript", "-e", head+"do shell script \"cd \" & quoted form of (system attribute \"TEST_DIR\") & linefeed & scriptText")
		cmd.Stdin = strings.NewReader(src)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "TEST_DIR=" + dir}
		return cmd.Run()
	}
	if err = run(strings.Replace(script, digest, strings.Repeat("0", 64), 1)); err == nil {
		t.Fatal("wrong staged digest accepted")
	}
	if err = run(script); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(dir, tunnelLabel(host))
	got, err := os.ReadFile(filepath.Join(stage, "service"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatal("staged bytes differ", err)
	}
	if err = exec.CommandContext(t.Context(), "/usr/bin/plutil", "-lint", filepath.Join(stage, "service.plist")).Run(); err != nil {
		t.Fatal("invalid service plist", err)
	}
}
