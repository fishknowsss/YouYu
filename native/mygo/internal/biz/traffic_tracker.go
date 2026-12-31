package biz

import (
	"context"
	"errors"
	"sync"
	"time"
)

type TrafficTracker struct {
	ledger          *proxyLedger
	usageMu         sync.Mutex
	ack             string
	onUsageError    func()
	flushMu         sync.Mutex
	stateMu         sync.Mutex
	appliedOrder    uint64
	observedOrder   uint64
	observedAt      time.Time
	unknownBoundary time.Time
	observed        RuntimeStats
	observedNode    string
	sampleCtx       context.Context
	sampleCancel    context.CancelFunc
	record          func(int64, int64, string, int64, time.Time)
	onSample        func(controllerStats, string)
	onDials         func(controllerStats)
	onCheckpoint    func()
	onBoundaryFlush func()
	mihomo          *MihomoProcess
	stopCh          chan struct{}
	lastUpload      int64
	lastDownload    int64
	lastSampleAt    time.Time
	uploadRate      int64
	downloadRate    int64
}

func NewTrafficTracker(record func(int64, int64, string, int64, time.Time), mihomo *MihomoProcess) *TrafficTracker {
	return &TrafficTracker{
		record: record,
		ack:    "new",
		mihomo: mihomo,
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
	t.stateMu.Lock()
	t.settleLocked(0)
	t.sampleCtx = sampleCtx
	t.sampleCancel = sampleCancel
	t.stateMu.Unlock()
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
			_ = t.Flush(sampleCtx)
		}
	}()
}

func (t *TrafficTracker) CancelInFlight() {
	t.stateMu.Lock()
	cancel := t.sampleCancel
	t.sampleCancel = nil
	t.stateMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (t *TrafficTracker) Stop() {
	t.CancelInFlight()

	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.stateMu.Lock()
	if t.sampleCancel != nil {
		t.sampleCancel()
		t.sampleCancel = nil
	}
	t.sampleCtx = nil
	t.settleLocked(0)
	t.observedNode = ""
	t.unknownBoundary = time.Time{}
	t.observed = RuntimeStats{}
	t.stateMu.Unlock()
	if t.stopCh != nil {
		close(t.stopCh)
		t.stopCh = nil
	}
	t.lastUpload, t.lastDownload = 0, 0
	t.uploadRate, t.downloadRate = 0, 0
	t.lastSampleAt = time.Time{}
}

// Consecutive requests and a reset can share a Windows clock tick.
// Order them at dispatch, independently of the timestamps used for rates.
func (t *TrafficTracker) settleLocked(order uint64) {
	// Only a session or routing boundary invalidates every outstanding read.
	if order == 0 {
		order = t.mihomo.usageSequence.Add(1)
	}
	t.appliedOrder = order
	if t.observedOrder <= order {
		t.observedOrder = order
		t.observedAt = time.Time{}
	}
}

func (t *TrafficTracker) observeUsage(order uint64, stats RuntimeStats, node string) {
	t.stateMu.Lock()
	defer t.stateMu.Unlock()
	if t.sampleCtx != nil && order > t.observedOrder && stats.UploadTotal >= 0 && stats.DownloadTotal >= 0 {
		t.observedOrder = order
		t.observedAt, t.observed, t.observedNode = time.Now(), stats, node
	}
}

// Reuse the ten-second sample and final read. Only the accounting reader
// acknowledges batches, never a connection preview or rate display.
func (t *TrafficTracker) readUsage(ctx context.Context, query string) (controllerStats, error) {
	if t.ledger == nil || query == "" {
		return t.mihomo.readSummary(ctx, query)
	}
	for {
		t.usageMu.Lock()
		ack := t.ack
		t.usageMu.Unlock()
		stats, err := t.mihomo.readSummary(ctx, query+"&usage="+ack)
		batch := stats.Usage
		stats.Usage = nil
		if err != nil || batch == nil {
			return stats, err
		}
		accepted, err := t.commitUsage(ack, batch)
		if err != nil {
			if t.onUsageError != nil {
				t.onUsageError()
			}
			if query == "?sample=final" {
				return stats, err
			}
			return stats, nil
		}
		if !batch.More && (accepted || query != "?sample=final") {
			return stats, nil
		}
	}
}

// Concurrent samples may return out of order. Only the caller advancing
// the current acknowledgement can commit, never a late duplicate.
func (t *TrafficTracker) commitUsage(ack string, b *proxyBatch) (bool, error) {
	t.usageMu.Lock()
	defer t.usageMu.Unlock()
	if t.ack != ack {
		return false, nil
	}
	if err := t.ledger.commit(b); err != nil {
		return false, err
	}
	t.ack = b.ID
	return true, nil
}

func (t *TrafficTracker) finalSample() error {
	t.CancelInFlight()
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	if t.stopCh == nil {
		return nil
	}
	// One deadline allows a slow valid response and a retry on fast failure.
	// Never initiate route recovery during stop.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := errors.New("代理内核已退出")
	retry := ""
	if t.ledger != nil {
		retry = "?sample=final"
	}
	for _, query := range []string{"?sample=final", retry} {
		if !t.mihomo.IsRunning() || ctx.Err() != nil {
			break
		}
		var stats controllerStats
		stats, err = t.readUsage(ctx, query)
		if err == nil {
			at := time.Now()
			if t.onDials != nil {
				t.onDials(stats)
			}
			t.addSample(0, stats.RuntimeStats, t.mihomo.sampledNode(stats.Selected), at)
			return nil
		}
	}
	t.stateMu.Lock()
	at, stats, node := t.observedAt, t.observed, t.observedNode
	t.stateMu.Unlock()
	if !at.IsZero() && stats.UploadTotal >= t.lastUpload && stats.DownloadTotal >= t.lastDownload {
		t.addSample(0, stats, node, at)
	}
	return err
}

func (t *TrafficTracker) Flush(ctx context.Context) error {
	order := t.mihomo.usageSequence.Add(1)
	t.stateMu.Lock()
	active := t.sampleCtx != nil
	t.stateMu.Unlock()
	if !active || ctx.Err() != nil || !t.mihomo.IsRunning() {
		return nil
	}
	stats, err := t.readUsage(ctx, "?sample=1")
	if err != nil {
		return err
	}
	// Apply dial deltas in sample order, but write the history after releasing flushMu.
	if len(stats.Dials) > 0 && t.onCheckpoint != nil {
		defer t.onCheckpoint()
	}
	// A switch, stop or restart can settle a later reading while HTTP is pending.
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	if t.stopCh == nil || order <= t.appliedOrder || ctx.Err() != nil {
		return nil
	}
	if stats.SampledAt > 0 && stats.SampledAt < t.lastSampleAt.UnixMilli() && (stats.UploadTotal < t.lastUpload || stats.DownloadTotal < t.lastDownload) {
		return nil
	}
	stats.routeOrder = order
	route := t.mihomo.sampledRoute(stats.Selected)
	now := time.Now()
	t.addSample(order, stats.RuntimeStats, usageLeaf(route), now)
	stats.UploadPerSecond = t.uploadRate
	stats.DownloadPerSecond = t.downloadRate
	if t.onDials != nil {
		t.onDials(stats)
	}
	if t.onSample != nil {
		t.onSample(stats, route)
	}
	return nil
}

// A mode switch needs counters only.
// If a concurrent read or slow controller prevents a clean boundary,
// retain every byte but do not assign the mixed interval to either node.
func (t *TrafficTracker) beforeModeChange(ctx context.Context) {
	if t.flushMu.TryLock() {
		defer t.flushMu.Unlock()
		if t.stopCh == nil {
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
		defer cancel()
		if stats, err := t.mihomo.readSummary(ctx, "?sample=final"); err == nil {
			t.addSample(0, stats.RuntimeStats, t.mihomo.sampledNode(stats.Selected), time.Now())
			if t.onBoundaryFlush != nil {
				t.onBoundaryFlush()
			}
			return
		}
	}
	t.markUnknownBoundary()
	if t.onBoundaryFlush != nil {
		t.onBoundaryFlush()
	}
}

func (t *TrafficTracker) markUnknownBoundary() {
	t.stateMu.Lock()
	t.unknownBoundary = time.Now()
	t.stateMu.Unlock()
}

func (t *TrafficTracker) beforeNodeChange(target string) selectionSample {
	return func(order uint64, groups map[string]mihomoProxyItem, stats *RuntimeStats) {
		current := t.mihomo.groupUsageNode(groups)
		if current != "" && current == target {
			return
		}
		if stats == nil {
			t.markUnknownBoundary()
			if t.onBoundaryFlush != nil {
				t.onBoundaryFlush()
			}
			return
		}
		t.flushMu.Lock()
		defer t.flushMu.Unlock()
		if t.stopCh != nil && order > t.appliedOrder {
			t.addSample(0, *stats, current, time.Now())
			if t.onBoundaryFlush != nil {
				t.onBoundaryFlush()
			}
		}
	}
}

func (t *TrafficTracker) addSample(order uint64, stats RuntimeStats, node string, now time.Time) {
	// Map the controller clock onto this process's monotonic clock. Keep
	// the request ordering guard separate so a late reply cannot rewind it.
	if stats.SampledAt > 0 {
		now = now.Add(time.UnixMilli(stats.SampledAt).Sub(now))
		if now.Before(t.lastSampleAt) {
			now = t.lastSampleAt
		}
	}
	t.stateMu.Lock()
	t.settleLocked(order)
	if t.lastSampleAt.Before(t.unknownBoundary) {
		node = ""
	}
	t.stateMu.Unlock()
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
}
