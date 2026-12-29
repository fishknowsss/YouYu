package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestTunnelGrantReuse(t *testing.T) {
	down := errors.New("service unavailable")
	installed, requests, queries := false, 0, 0
	probe := func() error {
		if !installed {
			return down
		}
		return nil
	}
	load := func() (bool, error) {
		queries++
		return installed, nil
	}
	request := func() error {
		requests++
		installed = true
		return nil
	}
	for range 3 {
		if err := ensureTunnelService(t.Context(), probe, load, request); err != nil {
			t.Fatal(err)
		}
	}
	if requests != 1 || queries != 1 {
		t.Fatalf("expected one query and one grant, got %d and %d", queries, requests)
	}
	missing := func() (bool, error) { return false, nil }
	present := func() (bool, error) { return true, nil }
	unresponsive := func() error { return down }
	unknown := func() (bool, error) { return false, context.DeadlineExceeded }
	if err := ensureTunnelService(t.Context(), unresponsive, unknown, request); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("indeterminate service: %v", err)
	}
	if err := ensureTunnelService(t.Context(), unresponsive, present, request); !errors.Is(err, down) {
		t.Fatalf("unresponsive service: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	if err := ensureTunnelService(ctx, unresponsive, func() (bool, error) {
		cancel()
		return missing()
	}, request); !errors.Is(err, context.Canceled) || requests != 1 {
		t.Fatalf("unexpected authorization after failed query, probe or cancellation: %d, %v", requests, err)
	}
	if err := ensureTunnelService(t.Context(), unresponsive, missing, request); !errors.Is(err, down) || requests != 2 {
		t.Fatalf("bootstrap without authenticated reply: %d, %v", requests, err)
	}
}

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
	run("/usr/bin/codesign", "--force", "--sign", "-", "--options", "runtime", "--identifier", tunnelName, exe)
	payload, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	testTunnelStaging(t, payload)
	t.Run("registration", func(t *testing.T) { testTunnelRegistration(t, payload) })
}

func testTunnelRegistration(t *testing.T, payload []byte) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	base := filepath.Join(dir, "helpers")
	daemons := filepath.Join(dir, "daemons")
	must(os.Mkdir(daemons, 0755))
	must(os.Chmod(daemons, 0755))
	dest, plist := filepath.Join(base, tunnelID), filepath.Join(daemons, tunnelID+".plist")
	loaded, fail := filepath.Join(dir, "loaded"), filepath.Join(dir, "fail")
	run := func(src string) error {
		t.Helper()
		src = strings.NewReplacer("/Library/PrivilegedHelperTools", "$PWD/helpers", "/Library/LaunchDaemons", "$PWD/daemons",
			"/bin/launchctl", "control", "'0:", "'"+strconv.Itoa(os.Getuid())+":").Replace(src)
		if strings.Contains(src, "launchctl") || strings.Contains(src, "/Library/") || !strings.Contains(src, "base=$PWD/helpers") {
			t.Fatal("registration fixture escaped temporary paths")
		}
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-s")
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(`control() {
  case "$1" in
    print) [ -f loaded ] || return 113 ;;
    bootout) /bin/rm loaded; [ ! -f interrupted ] ;;
    bootstrap)
      if [ -f fail ]; then /bin/rm fail; return 1; fi
      [ -f "$3" ] && [ -x "$dest/service" ] && /usr/bin/touch loaded ;;
    *) return 1 ;;
  esac
}
` + src)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %.300s", err, out)
		}
		return nil
	}
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	host := strings.Repeat("a", 40)
	first, err := tunnelScript(host, payload, digest)
	must(err)
	next, err := tunnelScript(strings.Repeat("b", 40), payload, digest)
	must(err)
	must(run(first))
	interrupted := filepath.Join(dir, "interrupted")
	must(os.WriteFile(interrupted, nil, 0600))
	if run(next) == nil {
		t.Fatal("bootout failure was ignored")
	}
	_, err = os.Stat(loaded)
	must(err)
	must(os.Remove(interrupted))
	must(os.Remove(loaded))
	must(os.Rename(plist, plist+".old"))
	must(os.Rename(dest, dest+".old"))
	unknown := filepath.Join(dest+".old", ".private")
	must(os.WriteFile(unknown, []byte("preserve"), 0600))
	if run(tunnelCheckCleanup(host)) == nil {
		t.Fatal("unrecognized backup was removed")
	}
	data, err := os.ReadFile(unknown)
	must(err)
	if string(data) != "preserve" {
		t.Fatal("changed unrelated backup entry")
	}
	must(os.Remove(unknown))
	must(os.WriteFile(filepath.Join(dest+".old", "hosts"), []byte(host+"\n"+strings.Repeat("c", 40)+"\n"), 0644))
	must(run(first))
	must(os.WriteFile(fail, nil, 0600))
	if run(next) == nil {
		t.Fatal("failed bootstrap accepted")
	}
	actual, err := os.ReadFile(filepath.Join(dest, "hosts"))
	must(err)
	if string(actual) != host+"\n" {
		t.Fatal("rollback lost previous grant")
	}
	_, err = os.Stat(loaded)
	must(err)
	must(os.Mkdir(dest+".old", 0755))
	must(os.Chmod(dest+".old", 0755))
	must(os.WriteFile(filepath.Join(dest+".old", "hosts"), []byte(host+"\n"), 0600))
	if ok, err := tunnelFilesMatch(dest, host, digest); !ok || err != nil {
		t.Fatal("lost registration", err)
	}
	must(os.Remove(filepath.Join(dest, "hosts")))
	if ok, err := tunnelFilesMatch(dest, host, digest); ok || err != nil {
		t.Fatal("missing authorization should permit re-registration", err)
	}
	must(run(next))
	must(os.Remove(loaded))
	must(os.Rename(plist, plist+".old"))
	must(os.Rename(dest, dest+".old"))
	must(os.Remove(filepath.Join(dest+".old", "hosts")))
	must(run(tunnelCheckCleanup(host)))
	for _, name := range []string{dest, dest + ".old", plist, plist + ".old", loaded} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			t.Fatal("leftover after removal", name)
		}
	}
}

func TestTunnelListenerChildHelper(t *testing.T) {
	mode := os.Getenv("YOUYU_TEST_LISTENER_CHILD")
	if mode == "" {
		return
	}
	tcpAddr := "127.0.0.1:0"
	udpMixedHost := "127.0.0.1"
	udpDNSAddr := "127.0.0.1:0"
	switch mode {
	case "loopback":
	case "allowlan":
		tcpAddr = ":0"
		udpMixedHost = ""
	case "wildcard-dns":
		udpDNSAddr = "0.0.0.0:0"
	case "no-udp-mixed":
	default:
		t.Fatalf("unknown mode %s", mode)
	}
	// TCP and UDP use independent ephemeral port pools. Reserve both
	// before announcing a shared port to the parent.
	var mixedPort int
	for attempt := 0; ; attempt++ {
		tcpLn, err := net.Listen("tcp", tcpAddr)
		if err != nil {
			t.Fatal(err)
		}
		mixedPort = tcpLn.Addr().(*net.TCPAddr).Port
		if mode != "no-udp-mixed" {
			network := "udp4"
			if udpMixedHost == "" {
				network = "udp"
			}
			udpMixed, err := net.ListenPacket(network, fmt.Sprintf("%s:%d", udpMixedHost, mixedPort))
			if err != nil {
				tcpLn.Close()
				if errors.Is(err, syscall.EADDRINUSE) && attempt < 7 {
					continue
				}
				t.Fatal(err)
			}
			defer udpMixed.Close()
		}
		defer tcpLn.Close()
		break
	}
	udpDNS, err := net.ListenPacket("udp4", udpDNSAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer udpDNS.Close()
	dnsPort := udpDNS.LocalAddr().(*net.UDPAddr).Port
	fmt.Printf("READY %d %d\n", mixedPort, dnsPort)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestTunnelServiceConfigOwnershipAndWatchdog(t *testing.T) {
	dir := t.TempDir()
	daemon := filepath.Join(dir, "studio.youyu.mac.tunnel")
	run := func(file string, args ...string) []byte {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), file, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %.400s", file, err, out)
		}
		return out
	}
	run("/usr/bin/clang",
		"-fobjc-arc", "-O2", "-mmacosx-version-min=14",
		"-DYY_MIHOMO_SHA256=\""+strings.Repeat("a", 64)+"\"",
		"-DYY_MIHOMO_CDHASH=\""+strings.Repeat("b", 40)+"\"",
		"-DYY_MIHOMO_SIZE=1ULL",
		"-framework", "Foundation", "-framework", "Security", "-framework", "SystemConfiguration",
		"product/tun/Service.m", "-o", daemon,
	)
	run("/usr/bin/strip", "-x", daemon)
	info, err := os.Stat(daemon)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 256*1024 {
		t.Fatalf("stripped TUN daemon exceeds 256 KiB limit: %d", info.Size())
	}

	// 1. Validate --check-config emits pure fixed relay with dns-hijack and loopback nameserver.
	cfgRaw := run(daemon, "--check-config")
	var parsed map[string]any
	if err := yaml.Unmarshal(cfgRaw, &parsed); err != nil {
		t.Fatalf("invalid relay yaml: %v\n%s", err, cfgRaw)
	}
	if parsed["allow-lan"] != false || parsed["find-process-mode"] != "off" || parsed["geo-auto-update"] != false {
		t.Fatalf("unexpected relay top-level flags: %+v", parsed)
	}
	for _, forbidden := range []string{"external-controller", "proxy-providers", "rule-providers", "external-ui", "mixed-port"} {
		if _, ok := parsed[forbidden]; ok {
			t.Fatalf("unexpected key %s in privileged relay config", forbidden)
		}
	}
	tun, _ := parsed["tun"].(map[string]any)
	dns, _ := parsed["dns"].(map[string]any)
	proxy := map[string]any{"name": "Local", "type": "socks5", "server": "127.0.0.1", "port": 12345, "udp": true}
	if parsed["external-controller-unix"] != "control.sock" ||
		!reflect.DeepEqual(tun["dns-hijack"], []any{"any:53", "tcp://any:53"}) ||
		!reflect.DeepEqual(dns["nameserver"], []any{"udp://127.0.0.1:12346"}) ||
		!reflect.DeepEqual(parsed["proxies"], []any{proxy}) || !reflect.DeepEqual(parsed["rules"], []any{"MATCH,Local"}) {
		t.Fatalf("unsafe relay controller, DNS or outbound:\n%s", cfgRaw)
	}

	// 2. Validate --check-target enforces direct parent, AllowLan wildcard on mixedPort, and loopback-only dnsPort.
	spawnListener := func(mode string) (*exec.Cmd, io.WriteCloser, int, int) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTunnelListenerChildHelper$")
		cmd.Env = append(os.Environ(), "YOUYU_TEST_LISTENER_CHILD="+mode)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		var mixedPort, dnsPort int
		sc := bufio.NewScanner(out)
		if !sc.Scan() {
			_ = in.Close()
			_ = cmd.Wait()
			t.Fatalf("listener helper %s produced no output", mode)
		}
		if _, err := fmt.Sscanf(sc.Text(), "READY %d %d", &mixedPort, &dnsPort); err != nil {
			_ = in.Close()
			_ = cmd.Wait()
			first := sc.Text()
			sc.Scan()
			t.Fatalf("listener helper %s output %q %q: %v", mode, first, sc.Text(), err)
		}
		return cmd, in, mixedPort, dnsPort
	}
	stopChild := func(cmd *exec.Cmd, in io.WriteCloser) {
		_ = in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	checkTarget := func(peerPID, childPID, mixedPort, dnsPort int, expectedExe string) bool {
		args := []string{"--check-target",
			strconv.Itoa(peerPID), strconv.Itoa(childPID), strconv.Itoa(mixedPort), strconv.Itoa(dnsPort)}
		if expectedExe != "" {
			args = append(args, expectedExe)
		}
		err := exec.CommandContext(t.Context(), daemon, args...).Run()
		return err == nil
	}

	selfPID := os.Getpid()
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode string
		want bool
	}{
		{"loopback", true},
		{"allowlan", true},
		{"wildcard-dns", false},
		{"no-udp-mixed", false},
	} {
		cmd, in, mixed, dns := spawnListener(tc.mode)
		got := checkTarget(selfPID, cmd.Process.Pid, mixed, dns, selfExe)
		if got != tc.want {
			stopChild(cmd, in)
			t.Fatalf("check-target mode=%s got=%v want=%v", tc.mode, got, tc.want)
		}
		if tc.mode == "loopback" {
			if checkTarget(selfPID, cmd.Process.Pid, mixed, dns, "/bin/sleep") {
				stopChild(cmd, in)
				t.Fatal("accepted child process whose executable does not match expected bundled binary")
			}
			if checkTarget(os.Getppid(), cmd.Process.Pid, mixed, dns, selfExe) {
				stopChild(cmd, in)
				t.Fatal("accepted non-parent peer pid")
			}
			if checkTarget(cmd.Process.Pid, cmd.Process.Pid, mixed, dns, selfExe) {
				stopChild(cmd, in)
				t.Fatal("accepted self as child")
			}
			if checkTarget(selfPID, cmd.Process.Pid, mixed, mixed, selfExe) {
				stopChild(cmd, in)
				t.Fatal("accepted identical mixed and dns ports")
			}
		}
		stopChild(cmd, in)
	}

	// 3. Validate --check-watchdog triggers immediately on both SIGKILL peer exit and liveness pipe EOF.
	for _, trigger := range []string{"proc-exit", "pipe-eof"} {
		t.Run("watchdog-"+trigger, func(t *testing.T) {
			sleeper := exec.CommandContext(t.Context(), "/bin/sleep", "30")
			if err := sleeper.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				_ = sleeper.Process.Kill()
				_ = sleeper.Wait()
			}()
			watch := exec.CommandContext(t.Context(), daemon, "--check-watchdog", strconv.Itoa(sleeper.Process.Pid))
			watchIn, err := watch.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			watchOut, err := watch.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := watch.Start(); err != nil {
				t.Fatal(err)
			}
			sc := bufio.NewScanner(watchOut)
			if !sc.Scan() || sc.Text() != "armed" {
				t.Fatalf("watchdog did not arm: %q", sc.Text())
			}
			start := time.Now()
			if trigger == "proc-exit" {
				_ = sleeper.Process.Kill()
			} else {
				_ = watchIn.Close()
			}
			done := make(chan error, 1)
			go func() {
				if !sc.Scan() || sc.Text() != "triggered" {
					done <- fmt.Errorf("unexpected watchdog output: %q", sc.Text())
					return
				}
				done <- watch.Wait()
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("watchdog %s failed: %v", trigger, err)
				}
				if elapsed := time.Since(start); elapsed > 2*time.Second {
					t.Fatalf("watchdog %s took too long: %v", trigger, elapsed)
				}
			case <-time.After(3 * time.Second):
				_ = watch.Process.Kill()
				t.Fatalf("watchdog %s timed out", trigger)
			}
			_ = watchIn.Close()
		})
	}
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
	_, script, ok := strings.Cut(script, "# stage begin")
	if !ok {
		t.Fatal("missing staging")
	}
	script, _, ok = strings.Cut(script, "# stage end")
	if !ok || strings.Contains(script, "launchctl") || strings.Contains(script, "/private/var") {
		t.Fatal("unsafe staging fixture")
	}
	dir := t.TempDir()
	script = "set -eu\numask 077\nlabel=" + tunnelLabel(host) + "\ndir=$PWD/$label\ndest=$dir\n/bin/mkdir -m 700 $dir\ntrap '/bin/rm -f $dir/service $dir/service.plist $dir/hosts; /bin/rmdir $dir' EXIT\n" + script + "trap - EXIT\n"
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
