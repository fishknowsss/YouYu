//go:build darwin && youyuhosted

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This preflight runs without privileges, including on a local bundle copy.
func TestHostedMacIdentity(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	hostedTunnelScript(t, exe)
}

func hostedTunnelScript(t *testing.T, exe string) (string, string) {
	t.Helper()
	host := hostHash()
	if !validCodeHash(host) || tunnelRegistered(host) {
		t.Fatal("invalid or previously loaded host")
	}
	helper := filepath.Join(filepath.Dir(exe), "../Library/LaunchServices", tunnelName)
	payload, err := os.ReadFile(helper)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	if digest != tunnelHelperDigest || !validCodeHash(tunnelHelperCDHash) {
		t.Fatal("unexpected service identity (check test package linker flags)")
	}
	requirement := `=identifier "` + tunnelName + `" and cdhash H"` + tunnelHelperCDHash + `"`
	if err := exec.Command("/usr/bin/codesign", "--verify", "--strict", "-R", requirement, helper).Run(); err != nil {
		t.Fatal("service signature does not match test caller", err)
	}
	script, err := tunnelScript(host, payload, digest)
	if err != nil {
		t.Fatal(err)
	}
	return host, script
}

// Test-only caller. Never built into either GUI. The workflow signs this test
// binary inside a disposable copy, retaining the distribution helper and core.
func TestHostedMacTunnel(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("GITHUB_REPOSITORY") != "fishknowsss/YouYu" ||
		os.Getenv("GITHUB_EVENT_NAME") != "workflow_dispatch" || os.Getenv("GITHUB_REF") != "refs/heads/main" ||
		os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "macOS" ||
		os.Getenv("YOUYU_TEST_HOSTED_TUN") != "1" || os.Getuid() == 0 {
		t.Fatal("only for an explicitly authorized, disposable GitHub-hosted Mac")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	root, e := filepath.EvalSymlinks(os.Getenv("RUNNER_TEMP"))
	if err != nil || e != nil || !filepath.IsAbs(root) || exe != filepath.Join(root, "relay-check", "YouYu.app", "Contents", "MacOS", "YouYu") {
		t.Fatal("unexpected test location")
	}
	host, script := hostedTunnelScript(t, exe)
	elevated := func(script string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/bin/sudo", "-n", "/usr/bin/env", "-i", "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "/bin/sh", "-s")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("service setup or cleanup failed: %.200s", out)
		}
		return err
	}
	// Never route a probe to the Internet. The only accepted SOCKS request
	// targets a documentation address and is answered entirely in memory.
	const ip = "192.0.2.111"
	route := func() string {
		out, err := exec.Command("/sbin/route", "-n", "get", "-inet", ip).Output()
		if err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "interface" {
					return strings.TrimSpace(v)
				}
			}
		}
		return ""
	}
	before := route()
	if before == "" || strings.HasPrefix(before, "utun") {
		t.Fatal("runner route is not isolated")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			c, e := listener.Accept()
			if e != nil {
				return
			}
			go answerTunnelProbe(c)
		}
	}()
	if err = elevated(script); err != nil {
		t.Fatal("temporary service bootstrap", err)
	}
	defer func() {
		if err := elevated(`set -eu
label=` + tunnelLabel(host) + `
/bin/launchctl bootout "system/$label"
dir="/private/var/run/$label"
[ ! -L "$dir" ] && [ "$(/usr/bin/stat -f '%u:%Lp' "$dir")" = '0:700' ] || exit 1
/bin/rm -f "$dir/service" "$dir/service.plist"
/bin/rmdir "$dir"
`); err != nil || tunnelRegistered(host) {
			t.Error("temporary service cleanup", err)
		}
		if route() != before {
			t.Error("route not restored")
		}
	}()
	if !tunnelRegistered(host) {
		t.Fatal("system service not visible to ordinary user")
	}
	if err = tunnelCall("start", listener.Addr().(*net.TCPAddr).Port); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tunnelCall("stop", 0); err != nil {
			t.Error(err)
		}
	}()
	if err = tunnelCall("status", 0); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(route(), "utun") {
		t.Fatal("test destination has no tunnel route")
	}
	c, err := net.DialTimeout("tcp4", ip+":4477", 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err = c.Write([]byte("YouYu")); err != nil {
		t.Fatal(err)
	}
	var reply [5]byte
	if _, err = io.ReadFull(c, reply[:]); err != nil || string(reply[:]) != "relay" {
		t.Fatal("missing loopback proof", err)
	}
	t.Log("privileged XPC and TUN to loopback SOCKS5 verified")
}

func answerTunnelProbe(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	var b [260]byte
	read := func(n int) bool { _, err := io.ReadFull(c, b[:n]); return err == nil }
	if !read(2) || b[0] != 5 || !read(int(b[1])) {
		return
	}
	if _, err := c.Write([]byte{5, 0}); err != nil || !read(10) || !bytes.Equal(b[:10], []byte{5, 1, 0, 1, 192, 0, 2, 111, 17, 125}) {
		return
	}
	if _, err := c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 17, 125}); err != nil || !read(5) || string(b[:5]) != "YouYu" {
		return
	}
	_, _ = c.Write([]byte("relay"))
}
