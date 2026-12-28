package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

func TestStagePendingHelper(t *testing.T) {
	if os.Getenv("YOUYU_TEST_STAGE_HELPER") != "1" {
		return
	}
	_ = install.Confirm("staged")
}

type fakeUpdateClient struct {
	checkFn    func(ctx context.Context, current string) (*update.Offer, error)
	downloadFn func(ctx context.Context, offer update.Offer, progress func(int64, int64)) (*update.File, error)
}

func (f *fakeUpdateClient) Check(ctx context.Context, current string) (*update.Offer, error) {
	if f.checkFn != nil {
		return f.checkFn(ctx, current)
	}
	return nil, nil
}

func (f *fakeUpdateClient) WithCheckObserver(func(string)) *update.Client { return nil }
func (f *fakeUpdateClient) RejectWithdrawn(string) *update.Client         { return nil }
func (f *fakeUpdateClient) CheckAtLeast(ctx context.Context, current, _ string) (*update.Offer, error) {
	return f.Check(ctx, current)
}

func (f *fakeUpdateClient) Download(ctx context.Context, offer update.Offer, progress func(int64, int64)) (*update.File, error) {
	if f.downloadFn != nil {
		return f.downloadFn(ctx, offer, progress)
	}
	return nil, errors.New("not configured")
}

func (f *fakeUpdateClient) CanResume(update.Offer) bool { return false }

func (f *fakeUpdateClient) Close() {}

func makeSignedTestOffer(t *testing.T, version string, size int64) (string, *update.Offer) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return signTestOffer(t, priv, version, size, false)
}

func signTestOffer(t *testing.T, priv ed25519.PrivateKey, version string, size int64, patch bool) (string, *update.Offer) {
	t.Helper()
	key := base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
	target := biz.UpdateChannel()
	r := update.Release{
		Target:  target,
		Version: version,
		Size:    size,
		SHA256:  fmt.Sprintf("%x", sha256.Sum256([]byte("payload"))),
	}
	r.URL = "https://github.com/fishknowsss/YouYu/releases/download/v" + version + "/" + r.Filename()
	msg := fmt.Appendf(nil, "YouYu Desktop Update v2\n%s\n%s\n%s\n%d\n%s\n", r.Version, r.Target, r.URL, r.Size, r.SHA256)
	r.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))
	if patch {
		d := update.ContentDelta{From: "2.1.0", Size: 512, ContentSize: 4096, Algorithm: "copy",
			SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("transfer"))), ContentSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("content")))}
		msg := fmt.Appendf(nil, "YouYu Desktop Content v1\n%s\n%s\n%s\n%s\n%d\n%s\n%d\n%s\n%s\n",
			d.From, r.Version, r.Target, r.SHA256, d.Size, d.SHA256, d.ContentSize, d.ContentSHA256, d.Algorithm)
		d.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg))
		r.Deltas = []update.ContentDelta{d}
	}
	offer, err := update.VerifyOffer(r, key, target, "2.1.0")
	if err != nil || offer == nil || (patch && len(offer.Release().Deltas) != 1) {
		t.Fatalf("VerifyOffer: %v", err)
	}
	return key, offer
}

func resetUpdatesTestState(t *testing.T) {
	t.Helper()
	origChecks := updateChecks
	updateChecks = newUpdateSchedule()
	origKey := updatePublicKey
	origVersion := productVersion
	origClient := newUpdateClient
	origCanApply := canApplyUpdateFn
	origConfirm := confirmInstallationFn
	origStage := stageUpdateFn
	origPrepare := prepareUpdateFn
	origQuit := quitAppFn
	origAccepting := acceptingInstallation
	origEngine := service.engine

	service.closing.Store(false)
	core.quitPending.Store(false)
	core.relaunch.Store(false)
	updates.mu.Lock()
	updates.state = desktopUpdateState{}
	updates.cancel = nil
	updates.offer = nil
	updates.withdrawn = ""
	updates.pending = nil
	updates.file = nil
	updates.mu.Unlock()
	for len(updateChanged) > 0 {
		<-updateChanged
	}

	t.Cleanup(func() {
		updates.mu.Lock()
		if updates.cancel != nil {
			updates.cancel()
		}
		updates.mu.Unlock()
		updates.op.Lock()
		updates.state = desktopUpdateState{}
		updates.cancel = nil
		updates.offer = nil
		updates.withdrawn = ""
		updates.pending = nil
		updates.file = nil
		updates.op.Unlock()

		updateChecks = origChecks
		updatePublicKey = origKey
		productVersion = origVersion
		newUpdateClient = origClient
		canApplyUpdateFn = origCanApply
		confirmInstallationFn = origConfirm
		stageUpdateFn = origStage
		prepareUpdateFn = origPrepare
		quitAppFn = origQuit
		acceptingInstallation = origAccepting
		firstDesktop = sync.Once{}
		service.mu.Lock()
		service.engine = origEngine
		service.mu.Unlock()
		service.closing.Store(false)
		core.quitPending.Store(false)
		core.relaunch.Store(false)
	})
}

func makeIsolatedEngine(t *testing.T) *biz.Service {
	t.Helper()
	engine, err := biz.NewService(biz.Options{
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = engine.Close() })
	return engine
}

func TestInstallUpdatePreconditionsAndAsyncLifecycle(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	key, offer := makeSignedTestOffer(t, "2.1.1", 4096)

	// 1. Missing public key rejects apply immediately with Chinese message.
	updatePublicKey = ""
	if err := manageUpdate(context.Background(), true); err == nil || err.Error() != "此本机版本使用手动更新" {
		t.Fatalf("expected manual update error, got %v", err)
	}

	// 2. Missing engine rejects apply immediately.
	updatePublicKey = key
	service.mu.Lock()
	service.engine = nil
	service.mu.Unlock()
	if err := manageUpdate(context.Background(), true); err == nil || err.Error() != "本机服务已关闭" {
		t.Fatalf("expected service closed error, got %v", err)
	}

	engine := makeIsolatedEngine(t)
	service.mu.Lock()
	service.engine = engine
	service.mu.Unlock()

	// 3. No available offer rejects apply immediately and updates failed state.
	if err := manageUpdate(context.Background(), true); err == nil {
		t.Fatal("expected error when no offer is available")
	}
	if st := updateState(); st.Status != "failed" || st.Message == "" {
		t.Fatalf("unexpected state after missing offer: %+v", st)
	}

	// 4. canApplyUpdate == false rejects apply immediately.
	updates.offer = offer
	setUpdate(desktopUpdateState{Status: "available", AvailableVersion: "2.1.1"})
	canApplyUpdateFn = func() bool { return false }
	if err := manageUpdate(context.Background(), true); err == nil || err.Error() != "请先安装 YouYu，再使用自动更新" {
		t.Fatalf("expected install-first error, got %v", err)
	}
	if st := updateState(); st.Status != "failed" {
		t.Fatalf("expected failed state when cannot apply, got %+v", st)
	}

	// 5. Async background download:
	//    - returns nil synchronously with downloading state & updateChanged signal
	//    - ignores caller RPC ctx cancellation (survives window hibernation/RPC timeout)
	//    - concurrent installUpdate / checkForUpdates while busy returns nil idempotently
	//    - completes stage -> prepare -> installing -> quitAppFn
	updates.offer = offer
	setUpdate(desktopUpdateState{Status: "available", AvailableVersion: "2.1.1"})
	for len(updateChanged) > 0 {
		<-updateChanged
	}
	canApplyUpdateFn = func() bool { return true }
	downloadStarted := make(chan struct{})
	releaseDownload := make(chan struct{})
	var rpcSurvived atomic.Bool
	var quitCalled atomic.Bool
	quitDone := make(chan struct{})

	tmpFile := filepath.Join(t.TempDir(), offer.Release().Filename())
	if err := os.WriteFile(tmpFile, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient {
		return &fakeUpdateClient{
			checkFn: func(context.Context, string) (*update.Offer, error) { return offer, nil },
			downloadFn: func(ctx context.Context, o update.Offer, progress func(int64, int64)) (*update.File, error) {
				close(downloadStarted)
				<-releaseDownload
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				rpcSurvived.Store(true)
				progress(2048, o.Release().Size)
				progress(o.Release().Size, o.Release().Size)
				return &update.File{Path: tmpFile}, nil
			},
		}
	}
	stageUpdateFn = func(_ context.Context, _ *update.File, _ update.Release) (*install.Pending, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.Command(os.Args[0], "-test.run=^TestStagePendingHelper$")
		cmd.Env = append(os.Environ(), "YOUYU_TEST_STAGE_HELPER=1")
		return install.Start(ctx, cmd, "staged")
	}
	prepareUpdateFn = func(_ context.Context, version string) error {
		if version != "2.1.1" {
			return fmt.Errorf("unexpected version %s", version)
		}
		return nil
	}
	quitAppFn = func() {
		if quitCalled.CompareAndSwap(false, true) {
			close(quitDone)
		}
	}

	rpcCtx, rpcCancel := context.WithCancel(context.Background())
	if err := manageUpdate(rpcCtx, true); err != nil {
		t.Fatalf("async installUpdate returned unexpected error: %v", err)
	}
	// Caller RPC cancels immediately (simulating window close/hibernation or RPC timeout).
	rpcCancel()

	st := updateState()
	if st.Status != "downloading" || st.Total != 4096 || st.Transferred != 0 || st.Percent != 0 || st.Message != "" {
		t.Fatalf("expected immediate downloading state, got %+v", st)
	}
	select {
	case <-updateChanged:
	default:
		t.Fatal("expected updateChanged emitted before returning")
	}

	<-downloadStarted
	// Busy idempotency: repeated installUpdate and checkForUpdates return nil without clobbering state.
	if err := manageUpdate(context.Background(), true); err != nil {
		t.Fatalf("busy installUpdate errored: %v", err)
	}
	if err := manageUpdate(context.Background(), false); err != nil {
		t.Fatalf("busy checkForUpdates errored: %v", err)
	}
	if cur := updateState(); cur.Status != "downloading" {
		t.Fatalf("busy call clobbered state: %+v", cur)
	}

	close(releaseDownload)
	select {
	case <-quitDone:
	case <-time.After(5 * time.Second):
		t.Fatal("background installUpdate did not complete and trigger quit")
	}
	if !rpcSurvived.Load() {
		t.Fatal("caller RPC cancellation aborted background download")
	}
	if cur := updateState(); cur.Status != "installing" {
		t.Fatalf("expected installing state, got %+v", cur)
	}
	// Wait for background goroutine to release updates.op and abort the test pending worker.
	updates.op.Lock()
	if updates.pending == nil {
		updates.op.Unlock()
		t.Fatal("expected pending worker recorded")
	}
	updates.pending.Abort()
	updates.pending = nil
	updates.op.Unlock()
}

func TestCloseForExitCancelsBackgroundDownloadCleanly(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	key, offer := makeSignedTestOffer(t, "2.1.2", 8192)
	updatePublicKey = key
	canApplyUpdateFn = func() bool { return true }
	engine := makeIsolatedEngine(t)
	service.mu.Lock()
	service.engine = engine
	service.mu.Unlock()

	updates.offer = offer
	setUpdate(desktopUpdateState{Status: "available", AvailableVersion: "2.1.2"})

	started := make(chan struct{})
	canceled := make(chan struct{})
	newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient {
		return &fakeUpdateClient{
			downloadFn: func(ctx context.Context, _ update.Offer, _ func(int64, int64)) (*update.File, error) {
				close(started)
				<-ctx.Done()
				close(canceled)
				return nil, ctx.Err()
			},
		}
	}

	if err := manageUpdate(context.Background(), true); err != nil {
		t.Fatalf("installUpdate failed: %v", err)
	}
	<-started

	core.quitPending.Store(true)
	if err := closeForExit(); err != nil {
		t.Fatalf("closeForExit returned error: %v", err)
	}
	select {
	case <-canceled:
	default:
		t.Fatal("closeForExit returned before canceling active background download")
	}
	if !updates.op.TryLock() {
		t.Fatal("updates.op remained locked after closeForExit")
	}
	updates.op.Unlock()
}

func TestInstallUpdateSyncQuitReentryNoDeadlock(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	key, offer := makeSignedTestOffer(t, "2.1.3", 1024)
	updatePublicKey = key
	canApplyUpdateFn = func() bool { return true }
	engine := makeIsolatedEngine(t)
	service.mu.Lock()
	service.engine = engine
	service.mu.Unlock()

	updates.offer = offer
	setUpdate(desktopUpdateState{Status: "available", AvailableVersion: "2.1.3"})

	tmpFile := filepath.Join(t.TempDir(), offer.Release().Filename())
	if err := os.WriteFile(tmpFile, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient {
		return &fakeUpdateClient{
			checkFn: func(context.Context, string) (*update.Offer, error) { return offer, nil },
			downloadFn: func(_ context.Context, _ update.Offer, _ func(int64, int64)) (*update.File, error) {
				return &update.File{Path: tmpFile}, nil
			},
		}
	}
	stageUpdateFn = func(_ context.Context, _ *update.File, _ update.Release) (*install.Pending, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.Command(os.Args[0], "-test.run=^TestStagePendingHelper$")
		cmd.Env = append(os.Environ(), "YOUYU_TEST_STAGE_HELPER=1")
		return install.Start(ctx, cmd, "staged")
	}
	prepareUpdateFn = func(context.Context, string) error { return nil }

	exited := make(chan error, 1)
	quitAppFn = func() {
		// Synchronously invoke closeForExit() from inside quitAppFn to prove
		// runInstallUpdate released updates.op before calling quit.
		exited <- closeForExit()
	}

	if err := manageUpdate(context.Background(), true); err != nil {
		t.Fatalf("installUpdate failed: %v", err)
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("synchronous closeForExit failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("synchronous quit callback deadlocked on updates.op")
	}
}

func TestDesktopMountedConfirmsSettingsUpgradeOnlyAfterInstallAck(t *testing.T) {
	rawV6 := []byte(`{"settingsVersion":6,"subscriptionUrl":"https://sub.example.com/v6","controllerSecret":"0123456789abcdef0123456789abcdef","mode":"rule","strategy":"auto","ruleProfile":"ruleset","systemProxyEnabled":true,"dnsEnhanced":true,"snifferEnabled":true,"tunEnabled":false,"strictRouteEnabled":true,"allowLan":false,"subscriptionRefreshIntervalHours":12}`)

	newDeferredEngine := func(t *testing.T) (*biz.Service, string) {
		t.Helper()
		dir := t.TempDir()
		settingsPath := filepath.Join(dir, "settings.json")
		if err := os.WriteFile(settingsPath, rawV6, 0o600); err != nil {
			t.Fatal(err)
		}
		engine, err := biz.NewService(biz.Options{
			DataDir:              dir,
			ResourcesDir:         t.TempDir(),
			AppVersion:           "2.2.0",
			DeferSettingsUpgrade: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = engine.Close() })
		if _, err := engine.CurrentSettings(); err != nil {
			t.Fatal(err)
		}
		return engine, settingsPath
	}

	t.Run("failed-confirm-keeps-v6", func(t *testing.T) {
		resetUpdatesTestState(t)
		acceptingInstallation = true
		engine, settingsPath := newDeferredEngine(t)
		service.mu.Lock()
		service.engine = engine
		service.mu.Unlock()

		confirmInstallationFn = func() error { return errors.New("pipe closed") }
		quitted := false
		quitAppFn = func() { quitted = true }

		finishDesktopMount(true)
		if !quitted {
			t.Fatal("expected quitAppFn when confirmInstallation fails")
		}
		got, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(rawV6) {
			t.Fatalf("settings.json overwritten despite failed confirmation: %s", string(got))
		}
	})

	t.Run("confirmed-install-persists-v7", func(t *testing.T) {
		resetUpdatesTestState(t)
		acceptingInstallation = true
		updatePublicKey = ""
		engine, settingsPath := newDeferredEngine(t)
		service.mu.Lock()
		service.engine = engine
		service.mu.Unlock()

		confirmed := false
		confirmInstallationFn = func() error {
			confirmed = true
			return nil
		}
		quitAppFn = func() { t.Error("unexpected quit on successful install confirmation") }

		finishDesktopMount(true)
		if !confirmed {
			t.Fatal("confirmInstallationFn was not called")
		}
		got, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), `"settingsVersion":7`) {
			t.Fatalf("settings.json was not upgraded to v7 after confirmation: %s", string(got))
		}
	})
}

type exitRestorePlatform struct {
	biz.PlatformAdapter
	fail bool
}

func (*exitRestorePlatform) PlatformName() string { return "darwin" }
func (p *exitRestorePlatform) RestoreSystemProxy(context.Context, string) error {
	if p.fail {
		return errors.New("simulated restore failure")
	}
	return nil
}

func TestInterruptedDownloadAfterRejectedExit(t *testing.T) {
	resetUpdatesTestState(t)
	platform := &exitRestorePlatform{}
	dir := t.TempDir()
	engine, err := biz.NewService(biz.Options{ResourcesDir: t.TempDir(), DataDir: dir, Platform: platform, AppVersion: "2.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { platform.fail = false; _ = engine.Close() })
	service.mu.Lock()
	service.engine = engine
	service.mu.Unlock()
	file := "proxy-ownership.plist"
	if runtime.GOOS == "windows" {
		file = "system-proxy-ownership.json"
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	platform.fail = true
	productVersion = "2.1.0"
	updatePublicKey, updates.offer = makeSignedTestOffer(t, "2.1.2", 8192)
	canApplyUpdateFn = func() bool { return true }
	setUpdate(desktopUpdateState{Status: "available", AvailableVersion: "2.1.2"})
	started := make(chan struct{})
	newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient {
		return &fakeUpdateClient{downloadFn: func(ctx context.Context, _ update.Offer, _ func(int64, int64)) (*update.File, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}}
	}
	if err = manageUpdate(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("download did not start")
	}
	d := &Desktop{requests: make(chan desktopRequest, 2)}
	server := &instanceServer{handle: d.handleInstance, accepted: make(map[string]time.Time)}
	wake := instanceRequest{"wake", []string{}}
	core.quitPending.Store(true)
	if server.deliver(wake) || len(d.requests) != 0 {
		t.Error("acknowledged a wake while the owner was exiting")
	}
	err = closeForExit()
	if err == nil || err.Error() != "simulated restore failure" {
		t.Fatalf("unexpected result %v", err)
	}
	core.quitPending.Store(false)
	if !server.deliver(wake) || !server.deliver(wake) || len(d.requests) != 1 {
		t.Error("wake not delivered exactly once after failed shutdown")
	}
	if !updates.op.TryLock() {
		t.Fatal("worker still running")
	}
	updates.op.Unlock()
	if state := updateState(); state.Status != "failed" || service.closing.Load() || updates.pending != nil || updates.cancel != nil {
		t.Fatal("interrupted download cannot retry", state)
	}
	if err := manageUpdate(t.Context(), false); err != nil || updateState().Status != "not-available" {
		t.Fatal("retry failed", err)
	}
}

func TestQuitBeforeUpdateCancellationRegistration(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	service.engine = makeIsolatedEngine(t)
	updatePublicKey, updates.offer = makeSignedTestOffer(t, "2.1.2", 8192)
	setUpdate(desktopUpdateState{Status: "available", AvailableVersion: "2.1.2"})
	canApplyUpdateFn = func() bool { core.quitPending.Store(true); return true }
	newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient {
		t.Error("started download after quit")
		return &fakeUpdateClient{}
	}
	if err := manageUpdate(t.Context(), true); err == nil || updateState().Status != "available" {
		t.Error("quit missed the cancel handle", err)
	}
}

func TestInstallTimeoutAllowsSteadySlowDownloads(t *testing.T) {
	if installTimeout(4096) != 5*time.Minute || installTimeout(34<<20) < 12*time.Minute || installTimeout(128<<20) > 15*time.Minute {
		t.Fatal("update time budget should scale with payload size and remain bounded")
	}
}

func TestRestoredPrefixDoesNotInflateTransferRate(t *testing.T) {
	var m transferMeter
	var st desktopUpdateState
	now := time.Now()
	m.apply(&st, 5000, 10000, 50000, now)
	if st.BytesPerSecond != 0 || st.Percent != 50 {
		t.Fatal(st)
	}
	m.apply(&st, 6000, 10000, 50000, now.Add(time.Second))
	if st.BytesPerSecond != 1000 {
		t.Fatal(st)
	}
	m.apply(&st, 10000, 10000, 50000, now.Add(2*time.Second))
	if st.DownloadPhase != "verifying" || st.BytesPerSecond != 0 {
		t.Fatal(st)
	}
	m.apply(&st, 500, 50000, 50000, now.Add(3*time.Second))
	if st.DownloadPhase != "full-download" || st.Percent != 1 || st.BytesPerSecond != 0 {
		t.Fatal(st)
	}
}

func TestStrictPolicyRecheckedAfterOffer(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	service.engine = makeIsolatedEngine(t)
	key, offer := makeSignedTestOffer(t, "2.1.2", 4096)
	updatePublicKey = key
	canApplyUpdateFn = func() bool { return true }
	calls := 0
	newUpdateClient = func(_, _ string, _ *biz.Service, strict bool) updateClient {
		calls++
		if calls != 1 || strict {
			t.Fatal("offline proxy-only request reached a client")
		}
		return &fakeUpdateClient{checkFn: func(context.Context, string) (*update.Offer, error) { return offer, nil }}
	}
	if err := manageUpdate(t.Context(), false); err != nil || updateState().Status != "available" {
		t.Fatal(err)
	}
	if _, err := service.engine.Dispatch(t.Context(), "saveSettings", []byte(`[{"updateProxyOnly":true},"advanced-save"]`)); err != nil {
		t.Fatal(err)
	}
	if err := manageUpdate(t.Context(), true); err == nil || !strings.Contains(err.Error(), "连接代理") || updates.cancel != nil {
		t.Fatal("stale automatic download", err)
	}
	failed := updateState()
	if err := checkOrInstall(t.Context(), false, true); !errors.Is(err, errWaitingForProxy) || updateState().Revision != failed.Revision {
		t.Fatal("silent check changed visible state", err)
	}
	if err := manageUpdate(t.Context(), false); err != nil || updateState().Status != "failed" || calls != 1 {
		t.Fatal("manual check not blocked", err)
	}
}

func TestTighteningPolicyCancelsBackgroundCheck(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	service.engine = makeIsolatedEngine(t)
	updatePublicKey, _ = makeSignedTestOffer(t, "2.1.2", 4096)
	newUpdateClient = func(_, _ string, _ *biz.Service, strict bool) updateClient {
		return &fakeUpdateClient{checkFn: func(ctx context.Context, _ string) (*update.Offer, error) {
			updatePolicyChanged(false)
			if ctx.Err() != nil {
				t.Fatal("unrelated preference canceled check")
			}
			updatePolicyChanged(true)
			if ctx.Err() != context.Canceled {
				t.Fatal("pending automatic check survived policy change")
			}
			return nil, ctx.Err()
		}}
	}
	if err := checkOrInstall(t.Context(), false, true); err != nil || updateState().Status != "idle" || updates.cancel != nil {
		t.Fatal(err)
	}
}

func TestInstallRejectsWithdrawnOffer(t *testing.T) {
	for _, failure := range []error{nil, context.DeadlineExceeded} {
		resetUpdatesTestState(t)
		productVersion = "2.1.0"
		service.engine = makeIsolatedEngine(t)
		key, offer := makeSignedTestOffer(t, "2.1.2", 4096)
		updatePublicKey = key
		canApplyUpdateFn = func() bool { return true }
		newUpdateClient = func(_, _ string, _ *biz.Service, _ bool) updateClient {
			return &fakeUpdateClient{checkFn: func(context.Context, string) (*update.Offer, error) {
				if offer != nil {
					return offer, nil
				}
				return nil, failure
			}}
		}
		if err := manageUpdate(t.Context(), false); err != nil || updateState().Status != "available" {
			t.Fatal("missing initial offer", err)
		}
		offer = nil
		if err := manageUpdate(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if err := manageUpdate(t.Context(), true); err == nil {
			t.Fatal("a superseded offer started downloading")
		}
	}
}

func TestInstallRechecksDownloadedReleaseBeforeStaging(t *testing.T) {
	resetUpdatesTestState(t)
	productVersion = "2.1.0"
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key, offer := signTestOffer(t, priv, "2.1.1", 4096, false)
	updatePublicKey = key
	_, newer := signTestOffer(t, priv, "2.1.2", 4096, false)
	_, replaced := signTestOffer(t, priv, "2.1.1", 8192, false)
	_, patched := signTestOffer(t, priv, "2.1.1", 4096, true)
	for _, tc := range []struct {
		name       string
		initial    *update.Offer
		latest     []*update.Offer
		err        error
		wantStages int
	}{
		{"withdrawn", offer, []*update.Offer{nil}, nil, 0},
		{"newer", offer, []*update.Offer{newer}, nil, 0},
		{"replaced", offer, []*update.Offer{replaced}, nil, 0},
		{"offline", offer, []*update.Offer{nil}, context.DeadlineExceeded, 0},
		{"unchanged", offer, []*update.Offer{offer}, nil, 1},
		{"patch removed", patched, []*update.Offer{offer}, nil, 0},
		{"withdrawn during fallback", patched, []*update.Offer{patched, nil}, nil, 1},
		{"full fallback", patched, []*update.Offer{patched, offer}, nil, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var downloads, checks, stages int
			client := &fakeUpdateClient{
				downloadFn: func(_ context.Context, candidate update.Offer, _ func(int64, int64)) (*update.File, error) {
					downloads++
					file := &update.File{}
					if deltas := candidate.Release().Deltas; len(deltas) > 0 {
						if downloads != 1 {
							t.Fatal("retried the rejected patch")
						}
						file.Content = &deltas[0]
					}
					return file, nil
				},
				checkFn: func(_ context.Context, current string) (*update.Offer, error) {
					if downloads != checks+1 || checks >= len(tc.latest) || current != productVersion || stages != checks {
						t.Fatal("wrong point for release confirmation")
					}
					checks++
					return tc.latest[checks-1], tc.err
				},
			}
			stageUpdateFn = func(context.Context, *update.File, update.Release) (*install.Pending, error) {
				stages++
				if stages != checks {
					t.Error("staged before confirmation")
				}
				return nil, errors.New("fixture stops before installation")
			}
			updates.op.Lock()
			runInstallUpdate(t.Context(), func() {}, client, *tc.initial, desktopUpdateState{Status: "downloading"})
			if downloads != checks || checks != len(tc.latest) || stages != tc.wantStages || updateState().Status != "failed" {
				t.Fatalf("downloads=%d checks=%d stages=%d status=%s", downloads, checks, stages, updateState().Status)
			}
		})
	}
}
