package update

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"time"
)

type patchPlan struct {
	patch                      *Delta
	content                    *ContentDelta
	saved, fullSaved, fullSize int64
}

func (c *Client) patchFor(r Release) patchPlan {
	var plan patchPlan
	if c.installedDir == "" {
		return plan
	}
	if p := r.contentFor(c.publicKey, c.current); p != nil {
		plan.content = p
		plan.patch = &Delta{From: p.From, Size: p.Size, SHA256: p.SHA256}
	} else if r.validDelta(c.publicKey, c.current) {
		plan.patch = r.Delta
	} else {
		return plan
	}
	plan.fullSize = r.Size
	plan.fullSaved = partialSize(c.cacheDir, r)
	plan.saved = partialSize(c.cacheDir, Release{Size: plan.patch.Size, SHA256: plan.patch.SHA256})
	// Prefer an almost complete installer. A few bytes from an interrupted
	// fallback shouldn't force a multi-megabyte download on a slow link.
	if r.Size-plan.fullSaved <= plan.patch.Size-plan.saved {
		return patchPlan{}
	}
	return plan
}

const (
	restoreHint = ".youyu-restore-v1"
	methodBytes = 2 * sampleBytes
)

var errTryFull = errors.New("正在比较更新方式")

// Persist only bounded local nanoseconds per MiB. Never reuse a network
// speed across launches or store URLs, subscription data or device IDs.
func recentRestore(cache string) time.Duration {
	dir, err := resumeDir(cache, false)
	if err != nil {
		return 0
	}
	defer dir.Close()
	f, err := resumeFile(dir, restoreHint, false)
	if err != nil {
		return 0
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() != 8 || time.Since(fi.ModTime()) > 90*24*time.Hour {
		return 0
	}
	var data [8]byte
	if _, err = io.ReadFull(f, data[:]); err != nil {
		return 0
	}
	n := time.Duration(binary.LittleEndian.Uint64(data[:]))
	if n < time.Millisecond || n > 150*time.Millisecond {
		return 0
	}
	return n
}

func recordRestore(cache string, size int64, elapsed time.Duration) {
	rate := elapsed * time.Duration(1<<20) / time.Duration(size)
	if rate < time.Millisecond || rate > 150*time.Millisecond {
		return
	}
	dir, err := resumeDir(cache, false)
	if err != nil {
		return
	}
	defer dir.Close()
	f, err := resumeFile(dir, restoreHint, true)
	if err != nil {
		return
	}
	defer f.Close()
	if lockResume(f) != nil {
		return
	}
	var data [8]byte
	binary.LittleEndian.PutUint64(data[:], uint64(rate))
	_, _ = f.WriteAt(data[:], 0)
}

type methodSample struct {
	start          time.Time
	local, history time.Duration
	full, content  int64
	// If non-nil, measure the full file's own connection before committing.
	confirm  func(time.Duration, int64) bool
	deadline time.Duration
}

func (p patchPlan) sample(cache string) *methodSample {
	if cache == "" || p.saved != 0 || p.fullSaved != 0 || p.patch.Size < 3*methodBytes {
		return nil
	}
	s := &methodSample{full: p.fullSize}
	if p.content != nil {
		s.content = p.content.ContentSize
		s.history = recentRestore(cache)
	}
	return s
}

func (s *methodSample) switchToFull(now time.Time, n, total int64) bool {
	if n < methodBytes {
		return false
	}
	elapsed := now.Sub(s.start)
	if s.confirm != nil {
		return !s.confirm(elapsed, n)
	}
	if n*3 > total || elapsed <= 0 || elapsed > time.Second {
		return false
	}
	// The local sample includes ordinary writes and hashing, not an extra
	// benchmark. Prefer actual restore history to a noisy first-use estimate.
	rate := s.history
	if rate == 0 {
		rate = min(25*time.Millisecond, max(2*time.Millisecond, 4*s.local*(1<<20)/time.Duration(n)))
	}
	cost := rate * time.Duration(s.content) / (1 << 20)
	if s.content == 0 { // Legacy patches also reproduce the entire gzip stream.
		cost = max(80*time.Millisecond, rate*25) * time.Duration(s.full) / (1 << 20)
	}
	patchETA := cost + elapsed*time.Duration(total-n)/time.Duration(n)
	// Reserve margin for a new handshake, full-package extraction and traffic.
	s.deadline = min(4*time.Second, patchETA*2/3-250*time.Millisecond)
	return s.deadline > 0 && elapsed*time.Duration(s.full)/time.Duration(n) < s.deadline
}

func (c *Client) tryFastFull(ctx context.Context, r Release, urls [2]string, dest string, progress func(int64, int64), s *methodSample) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wait := min(600*time.Millisecond, s.deadline/2)
	timer := time.AfterFunc(wait, cancel)
	defer timer.Stop()
	confirmed := false
	probe := &methodSample{confirm: func(elapsed time.Duration, n int64) bool {
		confirmed = timer.Stop() && elapsed*time.Duration(r.Size)/time.Duration(n) < s.deadline
		return confirmed
	}}
	report := func(n, total int64) {
		if confirmed && progress != nil {
			progress(n, total)
		}
	}
	return c.transfer(ctx, r, urls, dest, report, probe)
}
