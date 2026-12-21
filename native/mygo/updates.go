package main

import (
	"context"
	"errors"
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

var updates struct {
	op      sync.Mutex
	mu      sync.Mutex
	state   desktopUpdateState
	cancel  context.CancelFunc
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
	updates.state = state
	updates.mu.Unlock()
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
		go func() {
			if acceptingInstallation {
				if !ok || confirmInstallation() != nil {
					mygo.App.Quit()
					return
				}
			}
			service.mu.Lock()
			engine := service.engine
			service.mu.Unlock()
			if engine != nil {
				_ = engine.ResumeAfterRestart(context.Background())
			}
			startUpdateScheduler()
		}()
	})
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
						_ = checkOrInstall(context.Background(), false, true)
					}
					timer.Reset(24 * time.Hour)
				}
			}
		}()
	})
}

func manageUpdate(ctx context.Context, apply bool) error { return checkOrInstall(ctx, apply, false) }

func checkOrInstall(ctx context.Context, apply, background bool) error {
	if !updates.op.TryLock() {
		return nil
	}
	defer updates.op.Unlock()
	if core.quitPending.Load() || service.closing.Load() || updates.pending != nil {
		return nil
	}
	if updatePublicKey == "" {
		setUpdate(desktopUpdateState{Status: "not-available", Message: "此本机版本使用手动更新"})
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	updates.mu.Lock()
	updates.cancel = cancel
	updates.mu.Unlock()
	defer func() { cancel(); updates.mu.Lock(); updates.cancel = nil; updates.mu.Unlock() }()
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return errors.New("本机服务已关闭")
	}
	client := update.New(updatePublicKey, biz.UpdateChannel(), engine.MixedPort())
	defer client.Close()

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
	if !apply || updates.offer == nil || state.Status != "available" {
		state = desktopUpdateState{Status: "checking", CheckedAt: time.Now().UTC().Format(time.RFC3339)}
		if !background {
			setUpdate(state)
		}
		offer, err := client.Check(ctx, productVersion)
		if err != nil {
			return fail(err.Error())
		}
		updates.offer = offer
		if offer == nil {
			state.Status = "not-available"
			state.Message = "已是最新版本"
		} else {
			state.Status = "available"
			state.AvailableVersion = offer.Release().Version
		}
		setUpdate(state)
		return nil
	}

	r := updates.offer.Release()
	if !canApplyUpdate() {
		return fail("请先安装 YouYu，再使用自动更新")
	}
	state.Status = "downloading"
	state.Message = ""
	state.Total = r.Size
	setUpdate(state)
	file, err := client.Download(ctx, *updates.offer, func(n, total int64) {
		state.Transferred = n
		state.Percent = float64(n) * 100 / float64(total)
		setUpdate(state)
	})
	if err != nil {
		return fail(err.Error())
	}
	// Decompress in the worker before stopping a working network connection.
	worker, err := stageUpdate(ctx, file, r)
	if err != nil {
		_ = file.Remove()
		msg := "无法准备更新，当前版本已保留"
		if text := err.Error(); text != "" && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) && len([]rune(text)) <= 48 {
			msg = "无法准备更新：" + text
		}
		return fail(msg)
	}
	if _, err = service.call(ctx, "prepareUpdate", r.Version); err != nil {
		worker.Abort()
		_ = file.Remove()
		return fail("无法恢复原网络设置，请稍后重试")
	}
	updates.pending, updates.file = worker, file
	state.Status = "installing"
	setUpdate(state)
	mygo.App.Quit()
	return nil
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
