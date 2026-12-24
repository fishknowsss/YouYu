package biz

import (
	"context"
	"sync"
	"time"
)

type TrafficTracker struct {
	flushMu      sync.Mutex
	cancelMu     sync.Mutex
	sampleCtx    context.Context
	sampleCancel context.CancelFunc
	record       func(int64, int64, string, int64, time.Time)
	onSample     func(controllerStats, string)
	mihomo       *MihomoProcess
	onLog        func(string)
	stopCh       chan struct{}
	lastUpload   int64
	lastDownload int64
	lastSampleAt time.Time
	uploadRate   int64
	downloadRate int64
	skipAccount  bool
	recovery     codexRecovery
	recheck      *time.Timer
}

func NewTrafficTracker(record func(int64, int64, string, int64, time.Time), mihomo *MihomoProcess, onLog func(string)) *TrafficTracker {
	return &TrafficTracker{
		record: record,
		mihomo: mihomo,
		onLog:  onLog,
	}
}

func (t *TrafficTracker) Start() {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	if t.stopCh != nil {
		return
	}
	stopCh := make(chan struct{})
	sampleCtx, sampleCancel := context.WithCancel(context.Background())
	t.stopCh = stopCh
	t.cancelMu.Lock()
	t.sampleCtx = sampleCtx
	t.sampleCancel = sampleCancel
	t.cancelMu.Unlock()
	t.lastUpload, t.lastDownload = 0, 0
	t.lastSampleAt = time.Now()
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
			case <-t.mihomo.routeHint:
			}
			t.flushMu.Lock()
			if t.stopCh == stopCh {
				_ = t.sample(sampleCtx)
			}
			t.flushMu.Unlock()
		}
	}()
}

func (t *TrafficTracker) CancelInFlight() {
	t.cancelMu.Lock()
	cancel := t.sampleCancel
	t.sampleCancel = nil
	t.cancelMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (t *TrafficTracker) Stop() {
	t.CancelInFlight()

	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.cancelMu.Lock()
	if t.sampleCancel != nil {
		t.sampleCancel()
		t.sampleCancel = nil
	}
	t.sampleCtx = nil
	t.cancelMu.Unlock()
	if t.stopCh != nil {
		close(t.stopCh)
		t.stopCh = nil
	}
	t.lastUpload, t.lastDownload = 0, 0
	t.uploadRate, t.downloadRate = 0, 0
	t.lastSampleAt = time.Time{}
	t.skipAccount = false
	t.recovery.tracked = nil
	t.recovery.idle = nil
	if t.recheck != nil {
		t.recheck.Stop()
		t.recheck = nil
	}
}

func (t *TrafficTracker) cutover(ctx context.Context, commit func() error) error {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	if err := t.sample(ctx); err != nil {
		return err
	}
	return commit()
}

func (t *TrafficTracker) Flush(ctx context.Context) error {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	return t.sample(ctx)
}

func (t *TrafficTracker) finalSample() error {
	var err error
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		err = t.Flush(ctx)
		cancel()
		if err == nil || !t.mihomo.IsRunning() {
			break
		}
	}
	return err
}

func (t *TrafficTracker) sample(ctx context.Context) error {
	if t.stopCh == nil || !t.mihomo.IsRunning() {
		return nil
	}
	stats, err := t.mihomo.readStats(ctx, true)
	if err != nil {
		return err
	}
	node := t.mihomo.sampledNode(ctx, stats.Selected)
	now := time.Now()
	t.addSample(stats.RuntimeStats, node, now)
	stats.UploadPerSecond = t.uploadRate
	stats.DownloadPerSecond = t.downloadRate
	if t.onSample != nil {
		t.onSample(stats, node)
	}
	t.observeCodexConnections(ctx, stats.Waiting, now)
	return nil
}

func (t *TrafficTracker) beforeNodeChange(target string) selectionSample {
	return func(at time.Time, groups map[string]mihomoProxyItem, stats RuntimeStats) {
		sel, _ := findCurrentSelector(groups)
		current := resolveCurrentNode(groups, sel)
		if current == "" || current == target {
			return
		}
		t.flushMu.Lock()
		defer t.flushMu.Unlock()
		if t.stopCh != nil && !at.Before(t.lastSampleAt) {
			t.addSample(stats, current, at)
		}
	}
}

func (t *TrafficTracker) addSample(stats RuntimeStats, node string, now time.Time) {
	var upDelta, downDelta, durMs int64
	if !t.lastSampleAt.IsZero() {
		if stats.UploadTotal >= t.lastUpload {
			upDelta = stats.UploadTotal - t.lastUpload
		} else {
			upDelta = stats.UploadTotal
		}
		if stats.DownloadTotal >= t.lastDownload {
			downDelta = stats.DownloadTotal - t.lastDownload
		} else {
			downDelta = stats.DownloadTotal
		}
		durMs = now.Sub(t.lastSampleAt).Milliseconds()
	}
	t.lastUpload = stats.UploadTotal
	t.lastDownload = stats.DownloadTotal
	t.lastSampleAt = now

	if upDelta > 0 || downDelta > 0 || (node != "" && durMs > 0) {
		t.record(upDelta, downDelta, node, durMs, now)
	}
	if durMs > 0 {
		t.uploadRate = upDelta * 1000 / durMs
		t.downloadRate = downDelta * 1000 / durMs
	} else {
		t.uploadRate = 0
		t.downloadRate = 0
	}
	t.skipAccount = false
}
