package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

type desktopUpdateState = biz.AppUpdateSnapshot

// Set only in distribution builds. Development and acceptance builds do not
// contact public update services.
var updatePublicKey string
var updateChanged = make(chan struct{}, 1)
var updateEvent = mygo.NewEvent[desktopUpdateState]("youyu:update")
var firstDesktop, updateSchedule sync.Once

var desktopUpdateHistory update.RouteHistory
var errWaitingForProxy = errors.New("等待连接代理后再检查更新")

var updates struct {
	op      sync.Mutex
	mu      sync.Mutex
	state   desktopUpdateState
	cancel  context.CancelFunc
	strict  bool
	offer   *update.Offer
	pending *install.Pending
	file    *update.File
}

func updateState() desktopUpdateState {
	updates.mu.Lock()
	defer updates.mu.Unlock()
	v := updates.state
	if v.Status == "" {
		v.Status = "idle"
	}
	v.CurrentVersion, v.BuildChannel, v.UpdateChannel = productVersion, "standard", biz.UpdateChannel()
	return v
}

func setUpdate(state desktopUpdateState) {
	updates.mu.Lock()
	previous := updates.state.Status
	state.Revision = updates.state.Revision + 1
	updates.state = state
	updates.mu.Unlock()
	if previous != state.Status {
		service.mu.Lock()
		engine := service.engine
		service.mu.Unlock()
		if engine != nil {
			engine.RecordUpdate(previous, state)
		}
	}
	select {
	case updateChanged <- struct{}{}:
	default:
	}
}

// A rendered error page is useful for recovery but cannot acknowledge a swap.
func desktopMounted(ok bool) {
	if verifyWindow {
		return
	}
	if !ok && !acceptingInstallation {
		return
	}
	firstDesktop.Do(func() {
		go finishDesktopMount(ok)
	})
}

func finishDesktopMount(ok bool) {
	if acceptingInstallation {
		if !ok || confirmInstallationFn() != nil {
			quitAppFn()
			return
		}
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine != nil {
		if acceptingInstallation {
			_ = engine.ConfirmInstallation()
		}
		_ = engine.ResumeAfterRestart(context.Background())
	}
	startUpdateScheduler()
}

func startUpdateScheduler() {
	if updatePublicKey == "" {
		return
	}
	updateSchedule.Do(func() {
		go func() {
			timer := time.NewTimer(30 * time.Second)
			defer timer.Stop()
			for {
				select {
				case <-desktop.stop:
					return
				case now := <-timer.C:
					st := updateState()
					last, _ := time.Parse(time.RFC3339, st.CheckedAt)
					if now.Sub(last) >= 24*time.Hour {
						if errors.Is(checkOrInstall(context.Background(), false, true), errWaitingForProxy) {
							timer.Reset(15 * time.Minute)
							continue
						}
					}
					timer.Reset(24 * time.Hour)
				}
			}
		}()
	})
}

type updateClient interface {
	CanResume(update.Offer) bool
	Check(ctx context.Context, current string) (*update.Offer, error)
	Download(ctx context.Context, offer update.Offer, progress func(int64, int64)) (*update.File, error)
	Close()
}

var (
	newUpdateClient = func(key, target string, engine *biz.Service, strict bool) updateClient {
		dir, _ := currentApp()
		var cache string
		if root, err := os.UserCacheDir(); err == nil && filepath.IsAbs(root) {
			cache = filepath.Join(root, "YouYu", "updates-v1")
		}
		client := update.New(key, target).ForInstallation(productVersion, dir, cache).WithHistory(&desktopUpdateHistory, engine.UpdateNetworkGeneration())
		if strict || engine.CheckUpdateProxy() == nil {
			client.WithProxy(strict, engine.DialUpdateProxy)
		}
		return client
	}
	canApplyUpdateFn      = canApplyUpdate
	confirmInstallationFn = confirmInstallation
	stageUpdateFn         = stageUpdate
	prepareUpdateFn       = func(ctx context.Context, version string) error {
		_, err := service.call(ctx, "prepareUpdate", version)
		return err
	}
	quitAppFn = func() { mygo.App.Quit() }
)

func manageUpdate(ctx context.Context, apply bool) error { return checkOrInstall(ctx, apply, false) }

// Allow a slow but progressing connection (48 KiB/s) to finish. The downloader
// separately detects idle connections, and quit still cancels the task.
func installTimeout(size int64) time.Duration {
	transfer := time.Duration(size/(48<<10)) * time.Second
	return min(15*time.Minute, max(5*time.Minute, transfer+30*time.Second))
}

// Pair registration with closeForExit's cancellation under the same lock.
// The caller holds updates.op until finish has released the cancel handle.
func beginUpdateTask(parent context.Context, timeout time.Duration) (context.Context, func(), error) {
	updates.mu.Lock()
	defer updates.mu.Unlock()
	if core.quitPending.Load() || service.closing.Load() {
		return nil, nil, errors.New("正在退出，请稍候")
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	updates.cancel = cancel
	updates.strict = false
	return ctx, func() {
		cancel()
		updates.mu.Lock()
		updates.cancel = nil
		updates.mu.Unlock()
	}, nil
}

func updatePolicyChanged(only bool) {
	if !only {
		return
	}
	updates.mu.Lock()
	defer updates.mu.Unlock()
	if updates.cancel != nil && !updates.strict {
		updates.cancel()
	}
}

// Register cancellation before reading settings. A pending offer never carries
// permission to use the route selected for its earlier metadata check.
func updateTaskClient(ctx context.Context, engine *biz.Service) (updateClient, error) {
	only, err := engine.UpdateProxyOnly()
	if err != nil {
		return nil, errors.New("无法读取更新设置，请稍后重试")
	}
	updates.mu.Lock()
	updates.strict = only
	updates.mu.Unlock()
	if ctx.Err() != nil {
		return nil, errors.New("已取消更新")
	}
	if only {
		if err := engine.CheckUpdateProxy(); err != nil {
			return nil, err
		}
	}
	return newUpdateClient(updatePublicKey, biz.UpdateChannel(), engine, only), nil
}

func checkOrInstall(ctx context.Context, apply, background bool) error {
	if !updates.op.TryLock() {
		return nil
	}
	handOff := false
	defer func() {
		if !handOff {
			updates.op.Unlock()
		}
	}()
	if core.quitPending.Load() || service.closing.Load() || updates.pending != nil {
		if apply {
			return errors.New("正在退出或安装更新，请稍候")
		}
		return nil
	}
	if updatePublicKey == "" {
		msg := "此本机版本使用手动更新"
		setUpdate(desktopUpdateState{Status: "not-available", Message: msg})
		if apply {
			return errors.New(msg)
		}
		return nil
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return errors.New("本机服务已关闭")
	}

	state := updateState()
	fail := func(msg string) error {
		if !background {
			state.Status = "failed"
			state.Message = msg
			setUpdate(state)
		}
		if apply {
			return errors.New(msg)
		}
		return nil
	}

	if !apply {
		checkCtx, finish, err := beginUpdateTask(ctx, 5*time.Minute)
		if err != nil {
			return err
		}
		defer finish()

		client, err := updateTaskClient(checkCtx, engine)
		if err != nil {
			if background {
				return errWaitingForProxy
			}
			return fail(err.Error())
		}
		defer client.Close()

		state = desktopUpdateState{Status: "checking", CheckedAt: time.Now().UTC().Format(time.RFC3339)}
		if !background {
			setUpdate(state)
		}
		offer, err := client.Check(checkCtx, productVersion)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return fail("检查更新超时，请稍后重试")
			}
			if errors.Is(err, context.Canceled) {
				return fail("已取消检查更新")
			}
			return fail(err.Error())
		}
		updates.offer = offer
		if offer == nil {
			state.Status = "not-available"
			state.Message = "已是最新版本"
		} else {
			state.Status = "available"
			state.AvailableVersion = offer.Release().Version
			state.CanResume = client.CanResume(*offer)
		}
		setUpdate(state)
		return nil
	}

	if updates.offer == nil || state.Status != "available" {
		return fail("请先检查并确认可用更新")
	}
	if !canApplyUpdateFn() {
		return fail("请先安装 YouYu，再使用自动更新")
	}

	// The window RPC may end during hibernation. Only the app owns installation.
	offer := *updates.offer
	r := offer.Release()
	bgCtx, finish, err := beginUpdateTask(context.Background(), installTimeout(r.Size))
	if err != nil {
		return err
	}
	client, err := updateTaskClient(bgCtx, engine)
	if err != nil {
		finish()
		return fail(err.Error())
	}
	state.Status = "downloading"
	state.AvailableVersion = r.Version
	state.Total = r.Size
	state.DownloadPhase = "downloading"
	state.CanResume = false
	state.BytesPerSecond = 0
	state.Transferred = 0
	state.Percent = 0
	state.Message = ""
	setUpdate(state)

	handOff = true
	go runInstallUpdate(bgCtx, finish, client, offer, state)
	return nil
}

// The first sample can be a restored prefix. Only measure subsequent
// network bytes, and start a new interval on full-package fallback.
type transferMeter struct {
	at           time.Time
	start, total int64
}

func (m *transferMeter) apply(state *desktopUpdateState, n, total, full int64, now time.Time) {
	if total <= 0 {
		return
	}
	if m.total != total {
		state.BytesPerSecond = 0
		if m.total != 0 && total == full {
			state.DownloadPhase = "full-download"
		} else {
			state.DownloadPhase = "downloading"
		}
		*m = transferMeter{now, n, total}
	} else if elapsed := now.Sub(m.at); elapsed >= time.Second {
		state.BytesPerSecond = float64(max(0, n-m.start)) / elapsed.Seconds()
		m.start, m.at = n, now
	}
	state.Transferred, state.Total = n, total
	state.Percent = float64(n) * 100 / float64(total)
	if n == total {
		state.DownloadPhase = "verifying"
		state.BytesPerSecond = 0
	}
}

func runInstallUpdate(ctx context.Context, finish func(), client updateClient, offer update.Offer, state desktopUpdateState) {
	defer func() {
		staged := updates.pending != nil
		finish()
		updates.op.Unlock()
		// A synchronous quit hook may call closeForExit and take updates.op again.
		if staged {
			quitAppFn()
		}
	}()

	fail := func(msg string) {
		state.Status = "failed"
		state.Message = msg
		setUpdate(state)
	}

	r := offer.Release()
	defer client.Close()

	var meter transferMeter
	progress := func(n, total int64) {
		meter.apply(&state, n, total, r.Size, time.Now())
		setUpdate(state)
	}
	// A file can outlive its offer, including during the full-package retry.
	download := func(candidate update.Offer) (*update.File, error) {
		file, err := client.Download(ctx, candidate, progress)
		if err != nil {
			return nil, err
		}
		latest, err := client.Check(ctx, productVersion)
		if err == nil && latest != nil && ctx.Err() == nil {
			fresh := latest.Release()
			// The signed identity binds version, target, URL, size and digest.
			if fresh.Signature == r.Signature && fresh.TunnelSignature == r.TunnelSignature &&
				fresh.TunnelHost == r.TunnelHost && fresh.TunnelHelper == r.TunnelHelper &&
				(file.Content == nil || slices.Contains(fresh.Deltas, *file.Content)) {
				return file, nil
			}
		}
		_ = file.Remove()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, errors.New("无法确认最新版本，请稍后重试")
		}
		return nil, errors.New("可用版本已变化，请重新检查更新")
	}
	file, err := download(offer)
	if err != nil {
		if core.quitPending.Load() || service.closing.Load() {
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			fail("下载更新超时，请检查网络后重试")
			return
		}
		if errors.Is(err, context.Canceled) {
			fail("更新下载已取消")
			return
		}
		fail(err.Error())
		return
	}
	// Decompress in the worker before stopping a working network connection.
	worker, err := stageUpdateFn(ctx, file, r)
	// A content worker may reject a changed base or an incompatible layout.
	// Retry only before shutdown, while the authenticated network is intact.
	if err != nil && file.Content != nil && ctx.Err() == nil && !core.quitPending.Load() && !service.closing.Load() {
		_ = file.Remove()
		progress(0, r.Size)
		file, err = download(offer.FullOnly())
		if err != nil {
			if !core.quitPending.Load() && !service.closing.Load() {
				fail(err.Error())
			}
			return
		}
		worker, err = stageUpdateFn(ctx, file, r)
	}
	if err != nil {
		_ = file.Remove()
		if core.quitPending.Load() || service.closing.Load() {
			return
		}
		msg := "无法准备更新，当前版本已保留"
		if text := err.Error(); text != "" && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) && len([]rune(text)) <= 48 {
			msg = "无法准备更新：" + text
		}
		fail(msg)
		return
	}
	if err = prepareUpdateFn(ctx, r.Version); err != nil {
		worker.Abort()
		_ = file.Remove()
		if core.quitPending.Load() || service.closing.Load() {
			return
		}
		fail("无法恢复原网络设置，请稍后重试")
		return
	}
	updates.pending, updates.file = worker, file
	state.Status = "installing"
	state.Message = ""
	setUpdate(state)
}

// Cancel a download on user-initiated quit. Only the worker owning an already
// staged replacement may proceed after all service resources have closed.
func closeForExit() error {
	updates.mu.Lock()
	if updates.cancel != nil {
		updates.cancel()
	}
	updates.mu.Unlock()
	updates.op.Lock()
	defer updates.op.Unlock()
	// An already staged update owns the next launch.
	if updates.pending != nil {
		core.relaunch.Store(false)
	}
	err := service.close(core.relaunch.Load())
	if updates.pending == nil {
		if err != nil && updateState().Status == "downloading" {
			setUpdate(desktopUpdateState{Status: "failed", Message: "更新已中断，请重试"})
		}
		return err
	}
	worker, file := updates.pending, updates.file
	updates.pending, updates.file = nil, nil
	if err != nil {
		worker.Abort()
		_ = file.Remove()
		_, resumeErr := service.call(context.Background(), "cancelUpdate")
		setUpdate(desktopUpdateState{Status: "failed", Message: "未能完成更新，当前版本已保留"})
		return errors.Join(err, resumeErr)
	}
	if worker.Commit() != nil {
		_ = file.Remove()
		core.relaunch.Store(true)
	}
	return nil
}
