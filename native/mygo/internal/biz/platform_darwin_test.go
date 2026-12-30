package biz

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProxySessionReuseAndCancellation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	helper := filepath.Join(dir, "youyu-platform")
	journal := filepath.Join(dir, "record")
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
[ "$1" = proxy-session ] || exit 1
while read -r op port; do
 case "$op" in
 enable) echo "$$" > "$2"; echo ok;;
 rebind) echo 'error 网络已切换';;
 resume) exec /bin/sleep 20;;
 restore) test "$(cat "$2")" = "$$" || exit 1; rm "$2"; echo ok;;
 esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	p := NewDefaultPlatformAdapter(dir).(*darwinPlatformAdapter)
	defer p.closeProxySession()
	ctx := t.Context()
	if err := p.RestoreSystemProxy(ctx, journal); err != nil || p.proxy != nil {
		t.Fatal("created session on clean launch")
	}
	if err := p.EnableSystemProxy(ctx, journal, 12345); err != nil {
		t.Fatal(err)
	}
	first := p.proxy
	if err := p.RebindSystemProxy(ctx, journal, 12345); err == nil || err.Error() != "网络已切换" {
		t.Fatal(err)
	}
	if err := p.RestoreSystemProxy(ctx, journal); err != nil {
		t.Fatal(err)
	}
	if err := p.EnableSystemProxy(ctx, journal, 12345); err != nil || p.proxy != first {
		t.Fatal("did not reuse session", err)
	}
	c, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := p.resumeSystemProxy(c, journal, 12345); !errors.Is(err, context.DeadlineExceeded) || p.proxy != nil {
		t.Fatal("pending session survived cancellation", err)
	}
	if _, err := os.Stat(journal); err != nil {
		t.Fatal("lost journal")
	}
	if err := p.EnableSystemProxy(ctx, journal, 12345); err != nil || p.proxy == first {
		t.Fatal("cannot start fresh session", err)
	}
	if err := p.RestoreSystemProxy(ctx, journal); err != nil {
		t.Fatal(err)
	}
	p.closeProxySession()
	if p.proxy != nil {
		t.Fatal("session survived close")
	}
}

func TestDarwinDeviceKeyCacheAvoidsHelperPromptOnRestart(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "youyu-platform")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\ncase \"$1\" in\n  key|read-key) printf '12345678901234567890123456789012' ;;\n  *) exit 1 ;;\nesac\n"), 0700); err != nil {
		t.Fatal(err)
	}
	p := NewDefaultPlatformAdapter(dir).(*darwinPlatformAdapter)
	first, err := p.ReadSecretKey(dir, true)
	if err != nil || string(first) != "12345678901234567890123456789012" {
		t.Fatalf("first key read: %v", err)
	}
	if err := os.WriteFile(helper, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	second, err := p.ReadSecretKey(dir, false)
	if err != nil || string(second) != string(first) {
		t.Fatalf("cached key read: %v", err)
	}
	if info, err := os.Stat(filepath.Join(dir, "device-key.bin")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("cache permissions: %v %v", info, err)
	}
}

func TestDarwinDeviceKeyRejectsEmptyDirAndSymlink(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "youyu-platform")
	const keyHex = "abcdef0123456789abcdef0123456789"
	if err := os.WriteFile(helper, []byte("#!/bin/sh\ncase \"$1\" in\n  key|read-key) printf '"+keyHex+"' ;;\n  *) exit 1 ;;\nesac\n"), 0700); err != nil {
		t.Fatal(err)
	}
	p := NewDefaultPlatformAdapter(dir).(*darwinPlatformAdapter)

	// Empty storageDir must never read/write ./device-key.bin and must still resolve via helper.
	got, err := p.ReadSecretKey("", false)
	if err != nil || string(got) != keyHex {
		t.Fatalf("empty storageDir key read: %q %v", got, err)
	}

	// Symlink at device-key.bin must not be trusted; must fall back to helper.
	outside := filepath.Join(t.TempDir(), "outside.bin")
	if err := os.WriteFile(outside, []byte("99999999999999999999999999999999"), 0o600); err != nil {
		t.Fatal(err)
	}
	storage := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(storage, "device-key.bin")); err != nil {
		t.Fatal(err)
	}
	got, err = p.ReadSecretKey(storage, false)
	if err != nil || string(got) != keyHex {
		t.Fatalf("symlink cache was trusted or failed fallback: %q %v", got, err)
	}
}

func TestDarwinPlatformSwiftNetworksetupAndIsolatedChecks(t *testing.T) {
	t.Parallel()
	swiftSrc := filepath.Join("..", "..", "product", "platform.swift")
	if _, err := os.Stat(swiftSrc); err != nil {
		t.Fatalf("missing platform.swift: %v", err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "youyu-platform")
	compile := exec.Command("swiftc", "-Onone", swiftSrc, "-o", bin)
	if out, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("compile platform.swift failed: %v\n%s", err, out)
	}

	for _, cmd := range []string{"verify-restore", "verify-preferences", "verify-cross-nic", "verify-networksetup"} {
		out, err := exec.Command(bin, cmd).CombinedOutput()
		if err != nil {
			t.Fatalf("youyu-platform %s failed: %v\n%s", cmd, err, out)
		}
		if cmd == "verify-cross-nic" && !strings.Contains(string(out), `"uplink":"en9"`) {
			t.Fatalf("unexpected verify-cross-nic output: %q", out)
		}
	}

	// Verify proxy-session rejects invalid ports and cleanly handles restore when no journal exists.
	session := exec.Command(bin, "proxy-session", filepath.Join(dir, "absent-journal.plist"))
	session.Stdin = strings.NewReader("enable 0\nrebind 65536\nrestore\n")
	out, err := session.CombinedOutput()
	if err != nil {
		t.Fatalf("proxy-session failed: %v\n%s", err, out)
	}
	want := "error 无效的系统代理操作\nerror 无效的系统代理操作\nok\n"
	if string(out) != want {
		t.Fatalf("proxy-session output = %q, want %q", string(out), want)
	}
}

type firstWatch struct {
	*darwinPlatformAdapter
	started, read chan struct{}
}

func (p *firstWatch) WatchNetwork(ctx context.Context, journal string, emit func(string)) error {
	return p.darwinPlatformAdapter.WatchNetwork(ctx, journal, func(line string) {
		switch line {
		case "started":
			close(p.started)
		case "read":
			close(p.read)
		default:
			emit(line)
		}
	})
}

func TestLiveDarwinHotProxyInitialServiceChange(t *testing.T) {
	s, f := localDelivery(t)
	dir := t.TempDir()
	helper := filepath.Join(dir, "youyu-platform")
	if err := os.WriteFile(helper, []byte(`#!/bin/sh
case "$1" in
  uplink) echo en0;;
  watch)
    echo started
    while [ ! -f "$0.enabled" ]; do /bin/sleep 0.01; done
    if [ -f "$2" ] && [ "$(cat "$2")" = old ]; then echo '[]'; fi
    echo '{"services":["new"],"uplink":"en0"}'
    echo read
    exec /bin/sleep 30;;
  proxy-session)
    while read -r op port; do
      case "$op" in
        enable) echo old > "$2"; touch "$0.enabled";;
        rebind) echo new > "$2";;
        restore) rm "$2";;
        *) exit 1;;
      esac
      echo ok
    done;;
  *) exit 1;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	p := &firstWatch{NewDefaultPlatformAdapter(dir).(*darwinPlatformAdapter), make(chan struct{}), make(chan struct{})}
	s.platform, s.mihomo.platform = p, p
	s.opts.TunnelCall = func(context.Context, string, TunnelTarget) error { return nil }
	callSnapshot(t, s, "saveSettings", `[{"tunEnabled":true,"systemProxyEnabled":false}]`)
	callSnapshot(t, s, "start", "[]")
	select {
	case <-p.started:
	case <-time.After(3 * time.Second):
		t.Fatal("watch not started")
	}
	callSnapshot(t, s, "saveSettings", `[{"systemProxyEnabled":true}]`)
	select {
	case <-p.read:
	case <-time.After(3 * time.Second):
		t.Fatal("watch not ready")
	}
	data, err := os.ReadFile(s.proxyRec)
	if err != nil || string(data) != "new\n" {
		t.Fatalf("proxy on wrong service %q: %v", data, err)
	}
	f.checkLocal(t, s)
	callSnapshot(t, s, "stop", "[]")
	if s.hasProxyOwnershipRecord() {
		t.Fatal("proxy journal survived stop")
	}
}
