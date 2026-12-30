//go:build darwin && youyuhosted

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

// This preflight runs without privileges, including on a local bundle copy.
func TestHostedMacIdentity(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	host, _ := hostedTunnelScript(t, exe)
	if tunnelRPC(t.Context(), host, "probe", biz.TunnelTarget{}) == nil {
		t.Fatal("unregistered helper answered the authenticated probe")
	}
}

func hostedTunnelScript(t *testing.T, exe string) (string, string) {
	t.Helper()
	host := hostHash()
	if !validCodeHash(host) || tunnelRegistration() != 0 {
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
func TestHostedGrantProbe(t *testing.T) {
	want := os.Getenv("YOUYU_TEST_GRANT")
	if want == "" {
		return
	}
	defer closeTunnel()
	if validCodeHash(hostHash()) && (tunnelCall("probe", biz.TunnelTarget{}) == nil) == (want == "trusted") {
		return
	}
	t.Fatal("unexpected grant decision", want)
}

func checkHostedSuccessor(t *testing.T, exe, host string) {
	t.Helper()
	root := t.TempDir()
	copyApp := filepath.Join(root, "YouYu.app")
	source := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	run := func(file string, args ...string) string {
		out, err := exec.CommandContext(t.Context(), file, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %.200s", file, err, out)
		}
		return string(out)
	}
	run("/usr/bin/ditto", source, copyApp)
	run("/usr/bin/plutil", "-insert", "YouYuTestBuild", "-string", "successor", filepath.Join(copyApp, "Contents/Info.plist"))
	run("/usr/bin/codesign", "--force", "--sign", "-", "--options", "runtime", "--timestamp=none", copyApp)
	_, rest, _ := strings.Cut(run("/usr/bin/codesign", "-dv", "--verbose=4", copyApp), "CDHash=")
	successor, _, _ := strings.Cut(rest, "\n")
	if !validCodeHash(successor) || successor == host {
		t.Fatal("invalid successor")
	}
	probe := func(want string) {
		c := exec.CommandContext(t.Context(), filepath.Join(copyApp, "Contents/MacOS/YouYu"), "-test.run=^TestHostedGrantProbe$")
		c.Env = append(os.Environ(), "YOUYU_TEST_GRANT="+want)
		if out, e := c.CombinedOutput(); e != nil {
			t.Fatalf("successor %s: %v %.240s", want, e, out)
		}
	}
	closeTunnel()
	probe("untrusted")
	trustNextHost(successor)
	if ok, e := tunnelCompatible(t.Context(), successor); !ok || e != nil {
		t.Fatal("grant not persisted", e)
	}
	time.Sleep(1100 * time.Millisecond)
	probe("trusted")
}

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
	route := func(ip string) string {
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
	before := route(ip)
	if before == "" || strings.HasPrefix(before, "utun") {
		t.Fatal("runner route is not isolated")
	}
	discovery := make(map[string]string)
	for _, addr := range []string{"239.255.255.250", "224.0.0.251", "255.255.255.255"} {
		nic := route(addr)
		if nic == "" || strings.HasPrefix(nic, "utun") {
			t.Fatalf("missing baseline LAN route for %s: %q", addr, nic)
		}
		discovery[addr] = nic
	}
	checkDiscovery := func() {
		t.Helper()
		for addr, nic := range discovery {
			if got := route(addr); got != nic {
				t.Fatalf("discovery route for %s changed from %s to %q", addr, nic, got)
			}
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	probePort := listener.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, e := listener.Accept()
			if e != nil {
				return
			}
			go answerTunnelProbe(c)
		}
	}()
	ports, err := biz.AllocateDistinctRuntimePorts()
	if err != nil {
		t.Fatal(err)
	}
	mihomoExe := filepath.Join(filepath.Dir(exe), "../Resources/mihomo")
	workDir := t.TempDir()
	coreCfg := fmt.Sprintf(`mode: rule
allow-lan: false
mixed-port: %d
find-process-mode: off
geo-auto-update: false
dns:
  enable: true
  listen: 127.0.0.1:%d
  enhanced-mode: redir-host
  nameserver: ["127.0.0.1"]
proxies:
  - { name: Probe, type: socks5, server: 127.0.0.1, port: %d, udp: false }
rules:
  - MATCH,Probe
`, ports.MixedPort, ports.DNSPort, probePort)
	coreCmd := exec.Command(mihomoExe, "-d", workDir, "-f", "-")
	coreCmd.Dir = workDir
	coreCmd.Stdin = strings.NewReader(coreCfg)
	if err := coreCmd.Start(); err != nil {
		t.Fatal("start bundled mihomo:", err)
	}
	defer func() {
		_ = coreCmd.Process.Kill()
		_ = coreCmd.Wait()
	}()
	target := biz.TunnelTarget{ProcessID: uint32(coreCmd.Process.Pid), MixedPort: ports.MixedPort, DNSPort: ports.DNSPort}
	for deadline := time.Now().Add(5 * time.Second); !biz.OwnsTunnelTarget(target); {
		if time.Now().After(deadline) {
			t.Fatal("bundled mihomo did not open mixed/dns listeners")
		}
		time.Sleep(40 * time.Millisecond)
	}
	installed := false
	authorize := func() {
		t.Helper()
		err := ensureTunnelService(t.Context(),
			func() error { return tunnelRPC(t.Context(), host, "probe", biz.TunnelTarget{}) },
			func() (bool, error) { return tunnelServiceState(t.Context(), host) },
			func() error {
				if installed {
					return fmt.Errorf("requested a second authorization")
				}
				installed = true
				return elevated(script)
			})
		if err != nil {
			t.Fatal("temporary service authorization", err)
		}
	}
	defer func() {
		closeTunnel()
		if !installed {
			return
		}
		if err := elevated(tunnelCheckCleanup(host)); err != nil || tunnelRegistration() != 0 {
			t.Error("temporary service cleanup", err)
		}
		if route(ip) != before {
			t.Error("route not restored")
		}
	}()
	authorize()
	if !installed || tunnelRegistration() != 1 {
		t.Fatal("system service not visible to ordinary user")
	}
	defer func() {
		if err := tunnelCall("stop", biz.TunnelTarget{}); err != nil {
			t.Error(err)
		}
	}()
	for i := range 3 {
		if i == 2 {
			closeTunnel()
			if err := elevated("/bin/launchctl bootout system/" + tunnelID + " && /bin/launchctl bootstrap system " + tunnelPlist); err != nil {
				t.Fatal("persistent registration", err)
			}
			if ok, e := tunnelCompatible(t.Context(), host); !ok || e != nil {
				t.Fatal("lost grant on reload", e)
			}
		}
		authorize()
		if err = tunnelCall("start", target); err != nil {
			t.Fatal(err)
		}
		authorize()
		if err = tunnelCall("status", biz.TunnelTarget{}); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(route(ip), "utun") {
			t.Fatal("test destination has no tunnel route")
		}
		checkDiscovery()
		verifyTunnelRelay(t, ip)
		if err = tunnelCall("stop", biz.TunnelTarget{}); err != nil || route(ip) != before {
			t.Fatal("tunnel stop or route restoration failed", err)
		}
		checkDiscovery()
	}
	t.Log("SSDP, mDNS and broadcast routes preserved on all three starts and stops")
	checkHostedSuccessor(t, exe, host)
	t.Log("one grant, three starts, launchd reload, relay and CDHash rotation verified")
}

func verifyTunnelRelay(t *testing.T, ip string) {
	t.Helper()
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
