package tunwin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"golang.org/x/sys/windows"
	"gopkg.in/yaml.v3"
)

func TestRestrictedRelayConfiguration(t *testing.T) {
	for _, target := range []biz.TunnelTarget{
		{}, {ProcessID: 99, MixedPort: 443, DNSPort: 65535}, {ProcessID: 99, MixedPort: 65536, DNSPort: 4040},
		{ProcessID: 99, MixedPort: 25000, DNSPort: 25000}, {ProcessID: 99, MixedPort: 25000, DNSPort: -1},
	} {
		if _, err := relayConfig(target); err == nil {
			t.Fatal("invalid endpoint accepted")
		}
	}
	config, err := relayConfig(biz.TunnelTarget{ProcessID: 1, MixedPort: 20001, DNSPort: 20002})
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err = yaml.Unmarshal([]byte(config), &parsed); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"external-controller", "external-controller-pipe", "proxy-providers", "rule-providers", "external-ui", "post-up", "post-down", "mixed-port"} {
		if _, ok := parsed[key]; ok {
			t.Fatalf("unexpected privileged config key %s", key)
		}
	}
	if parsed["allow-lan"] != false || !strings.Contains(config, "udp://127.0.0.1:20002") || !strings.Contains(config, "server: 127.0.0.1, port: 20001") {
		t.Fatal("relay escaped loopback")
	}
}

func TestLockedExecutableRefusesReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "core.bin")
	data := []byte("not executable")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lockVerifiedCore(path, strings.Repeat("0", 64)); err == nil {
		t.Fatal("tampered core accepted")
	}
	f, err := lockVerifiedCore(path, fmt.Sprintf("%x", sha256.Sum256(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = os.WriteFile(path, []byte("other"), 0600); err == nil {
		t.Fatal("verified executable was replaceable")
	}
	if err = os.Rename(path, path+".old"); err == nil {
		t.Fatal("verified executable could be renamed")
	}
}

func TestWindowsCorePortOwnershipAndRelaySyntax(t *testing.T) {
	resources := os.Getenv("YOUYU_MIHOMO_DIR")
	if resources == "" {
		t.Skip("requires a verified offline core")
	}
	if !filepath.IsAbs(resources) {
		t.Fatal("absolute path required")
	}
	exe := filepath.Join(resources, "mihomo.exe")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	adapter := biz.NewDefaultPlatformAdapter("")
	ports, err := biz.AllocateDistinctRuntimePorts()
	if err != nil {
		t.Fatal(err)
	}
	st := biz.MihomoConfigInput{Ports: ports, Mode: "rule", RuleProfile: "subscription", DNSEnhanced: true, Secret: "local-test-controller-only",
		SubscriptionURL: "http://127.0.0.1/unused", SubscriptionConfigText: "proxies: [{name: local, type: direct}]\nproxy-groups: [{name: select, type: select, proxies: [local]}]\nrules: [\"MATCH,select\"]\n",
	}
	configuration, err := biz.BuildMihomoConfig(st)
	if err != nil {
		t.Fatal(err)
	}
	var vs map[string]any
	if err = yaml.Unmarshal([]byte(configuration), &vs); err != nil || vs["tun"] != nil {
		t.Fatal("test must not activate TUN")
	}
	// This child only exercises the ordinary non-TUN application config.
	dir := t.TempDir()
	cmd := exec.CommandContext(ctx, exe, "-d", dir, "-f", "-")
	cmd.Dir = dir
	cmd.Env = adapter.MihomoEnv()
	cmd.Stdin = strings.NewReader(configuration)
	release, err := adapter.StartChildProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { release(); _ = cmd.Wait() }()
	pid := uint32(cmd.Process.Pid)
	target := biz.TunnelTarget{ProcessID: pid, MixedPort: ports.MixedPort, DNSPort: ports.DNSPort}
	for deadline := time.Now().Add(4 * time.Second); ; {
		if biz.OwnsLoopbackListeners(pid, false, ports.MixedPort) && biz.OwnsLoopbackListeners(pid, true, ports.MixedPort) && biz.OwnsLoopbackListeners(pid, true, ports.DNSPort) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("missing core listeners tcp=%t udp=%t dns=%t", biz.OwnsLoopbackListeners(pid, false, ports.MixedPort), biz.OwnsLoopbackListeners(pid, true, ports.MixedPort), biz.OwnsLoopbackListeners(pid, true, ports.DNSPort))
		}
		time.Sleep(40 * time.Millisecond)
	}
	parent := uint32(os.Getpid())
	peer, err := verifyTarget(parent, target, exe)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(peer)
	if biz.OwnsLoopbackListeners(parent, false, target.MixedPort) {
		t.Fatal("attributed listener to wrong process")
	}
	bad := target
	bad.MixedPort = ports.ControllerPort
	if _, err = verifyTarget(parent, bad, exe); err == nil {
		t.Fatal("controller port accepted as mixed port")
	}
	if _, err = verifyTarget(uint32(os.Getppid()), target, exe); err == nil {
		t.Fatal("other parent accepted")
	}
	raw, err := relayConfig(target)
	if err != nil {
		t.Fatal(err)
	}
	// Mihomo -t only parses the fixed relay config and exits before startup.
	checkDir := t.TempDir()
	check := exec.CommandContext(ctx, exe, "-t", "-d", checkDir, "-f", "-")
	check.Dir = checkDir
	check.Env = adapter.MihomoEnv()
	check.Stdin = strings.NewReader(raw)
	var out bytes.Buffer
	check.Stdout, check.Stderr = &out, &out
	cleanup, err := adapter.StartChildProcess(check)
	if err == nil {
		err = check.Wait()
		cleanup()
	}
	if err != nil {
		t.Fatalf("relay syntax rejected: %v %s", err, out.String())
	}
}

func TestServePipeSessionReuseAndCrash(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// Scenario 1: start -> stop -> rejected start -> start(next) -> pipe EOF cleans up active relay.
	server, id, err := createPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if server != 0 {
			windows.CloseHandle(server)
		}
	}()
	client, err := openPipe(id)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(client)
	if err := pipeIO(ctx, server, connect, nil); err != nil {
		t.Fatal(err)
	}

	var startedTargets []biz.TunnelTarget
	var stoppedCount int
	var isReady bool
	sessionDone := make(chan error, 1)
	go func() {
		sessionDone <- servePipeSession(ctx, client, 0, sessionHooks{
			start: func(_ context.Context, target biz.TunnelTarget, _ <-chan pipeCommand) (*activeRelay, bool, error) {
				startedTargets = append(startedTargets, target)
				if target.MixedPort == 49999 {
					return nil, false, errPeer
				}
				isReady = true
				done := make(chan struct{})
				return &activeRelay{
					done: done,
					release: func() {
						stoppedCount++
						isReady = false
						close(done)
					},
				}, false, nil
			},
			alive:        func(windows.Handle) bool { return true },
			ready:        func() bool { return isReady },
			pollInterval: 50 * time.Millisecond,
		})
	}()

	t1 := biz.TunnelTarget{ProcessID: 1001, MixedPort: 30001, DNSPort: 30002}
	t2 := biz.TunnelTarget{ProcessID: 1002, MixedPort: 30011, DNSPort: 30012}
	bad := biz.TunnelTarget{ProcessID: 1003, MixedPort: 49999, DNSPort: 30022}

	f1, _ := encodeStartFrame(t1)
	if ack, err := exchangeCommand(ctx, server, f1[:]); err != nil || ack != respOK {
		t.Fatalf("first start failed: ack=%d err=%v", ack, err)
	}
	stopFrame := encodeStopFrame()
	if ack, err := exchangeCommand(ctx, server, stopFrame[:]); err != nil || ack != respOK {
		t.Fatalf("first stop failed: ack=%d err=%v", ack, err)
	}
	if stoppedCount != 1 {
		t.Fatalf("expected 1 relay stop, got %d", stoppedCount)
	}
	// Idempotent stop while idle.
	if ack, err := exchangeCommand(ctx, server, stopFrame[:]); err != nil || ack != respOK {
		t.Fatalf("idle stop failed: ack=%d err=%v", ack, err)
	}
	// Rejected start returns respErr and leaves session alive.
	fBad, _ := encodeStartFrame(bad)
	if ack, err := exchangeCommand(ctx, server, fBad[:]); err != nil || ack != respErr {
		t.Fatalf("expected respErr on bad start: ack=%d err=%v", ack, err)
	}
	// Second start succeeds in the same session.
	f2, _ := encodeStartFrame(t2)
	if ack, err := exchangeCommand(ctx, server, f2[:]); err != nil || ack != respOK {
		t.Fatalf("second start failed: ack=%d err=%v", ack, err)
	}
	// Closing server pipe stops active relay and exits cleanly.
	windows.CloseHandle(server)
	server = 0
	if err := <-sessionDone; err != nil {
		t.Fatalf("session did not exit cleanly on EOF: %v", err)
	}
	if stoppedCount != 2 || len(startedTargets) != 3 || startedTargets[0] != t1 || startedTargets[2] != t2 {
		t.Fatalf("unexpected lifecycle counts: stopped=%d targets=%+v", stoppedCount, startedTargets)
	}

	// Scenario 2: active relay crashes unexpectedly -> session exits with errNotReady.
	server2, id2, err := createPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(server2)
	client2, err := openPipe(id2)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(client2)
	if err := pipeIO(ctx, server2, connect, nil); err != nil {
		t.Fatal(err)
	}
	relayCrash := make(chan struct{})
	crashDone := make(chan error, 1)
	go func() {
		crashDone <- servePipeSession(ctx, client2, 0, sessionHooks{
			start: func(_ context.Context, _ biz.TunnelTarget, _ <-chan pipeCommand) (*activeRelay, bool, error) {
				return &activeRelay{done: relayCrash, release: func() {}}, false, nil
			},
			alive:        func(windows.Handle) bool { return true },
			ready:        func() bool { return true },
			pollInterval: 50 * time.Millisecond,
		})
	}()
	if ack, err := exchangeCommand(ctx, server2, f1[:]); err != nil || ack != respOK {
		t.Fatalf("crash scenario start failed: ack=%d err=%v", ack, err)
	}
	close(relayCrash)
	if err := <-crashDone; err != errNotReady {
		t.Fatalf("expected errNotReady on active relay crash, got %v", err)
	}
}
