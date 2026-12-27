package update

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"sync"
	"time"
)

const (
	sampleBytes        = 192 << 10
	readBytes          = 32 << 10
	maxProbes          = 6
	maxProbeWaste      = 2 << 20
	proxySlowWindows   = 7
	slowBytesPerSecond = 1 << 20
)

var (
	errDamaged         = errors.New("更新文件不完整或已损坏")
	errDownloadTimeout = errors.New("下载更新超时，请稍后重试")
	errWrite           = errors.New("无法写入更新目录")
	errRangeIgnored    = errors.New("更新来源不支持断点续传")
	errInterrupted     = errors.New("更新下载中断，请重试")
	errProxySlow       = errors.New("代理下载持续低速")
)

// File owns a private temporary directory until handed to the installer.
type File struct {
	Path string
	dir  string
}

func (f *File) Remove() error { return os.RemoveAll(f.dir) }

type downloadSink struct {
	f                 *os.File
	digest            hash.Hash
	written, reported int64
	last              time.Time
	release           Release
	report            func(int64, int64)
}

func (d *downloadSink) reset() error {
	if err := d.f.Truncate(0); err != nil {
		return err
	}
	if _, err := d.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	d.digest.Reset()
	d.written = 0
	return nil
}

func (d *downloadSink) append(data []byte) error {
	if _, err := d.f.Write(data); err != nil {
		return err
	}
	d.digest.Write(data)
	d.written += int64(len(data))
	if d.report != nil && d.written > d.reported && d.written < d.release.Size && time.Since(d.last) >= 150*time.Millisecond {
		d.reported = d.written
		d.last = time.Now()
		d.report(d.written, d.release.Size)
	}
	return nil
}

type chunk struct {
	offset int64
	data   []byte
	err    error
}

type stream struct {
	index  int
	cancel context.CancelFunc
	chunks chan chunk
}

func (s *stream) events() <-chan chunk {
	if s == nil {
		return nil
	}
	return s.chunks
}

// Each body has its own cancellation. The coordinator alone writes the file,
// advances its hash and reports progress, including when two sources overlap.
func (c *Client) startStream(ctx context.Context, wg *sync.WaitGroup, client *http.Client, index int, addr string, offset, total int64, requireRange bool) *stream {
	ctx, cancel := context.WithCancel(ctx)
	s := &stream{index, cancel, make(chan chunk)}
	wg.Go(func() {
		defer close(s.chunks)
		defer cancel()
		timeout := c.mirrorDownloadTimeout
		if c.direct != nil && client == c.http {
			timeout = min(timeout, c.proxyDownloadTimeout)
		}
		timer := time.AfterFunc(min(timeout, c.stallTimeout), cancel)
		defer timer.Stop()
		err := s.read(ctx, client, addr, offset, total, requireRange, func() { timer.Reset(c.stallTimeout) })
		select {
		case s.chunks <- chunk{err: err}:
		case <-ctx.Done():
		}
	})
	return s
}

func (s *stream) read(ctx context.Context, client *http.Client, addr string, offset, total int64, requireRange bool, touch func()) error {
	res, err := doGet(ctx, client, addr, offset)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusPartialContent {
		if res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, total-1, total) {
			return errDamaged
		}
	} else {
		// Give the other source a chance to honor a checkpoint before
		// accepting a complete restart. A probe must never discard a prefix.
		if requireRange && offset != 0 {
			return errRangeIgnored
		}
		offset = 0
	}
	encoding := res.Header.Get("Content-Encoding")
	if (res.ContentLength >= 0 && res.ContentLength != total-offset) || (encoding != "" && encoding != "identity") {
		return errDamaged
	}
	send := func(data []byte) bool {
		select {
		case s.chunks <- chunk{offset: offset, data: data}:
			offset += int64(len(data))
			return true
		case <-ctx.Done():
			return false
		}
	}
	// An unbuffered send hands off one buffer while the next read fills the other.
	var buffers [2][readBytes]byte
	for i := 0; ; i++ {
		buf := buffers[i%2][:]
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			if offset+int64(n) > total {
				return errDamaged
			}
			touch()
			if !send(buf[:n]) {
				return ctx.Err()
			}
		}
		if readErr != nil {
			return readErr
		}
	}
}

type rateWindow struct {
	start, lastByte time.Time
	offset          int64
	behind          int
}

func missesDeadline(now, deadline time.Time, remaining, rate float64) bool {
	return !deadline.IsZero() && remaining > 1.25*rate*deadline.Sub(now).Seconds()
}

// Sample entire windows, including quiet intervals. Repeatedly missing the
// remaining proxy budget calls for recovery, not a single slow TCP ramp-up.
func (w *rateWindow) slow(now time.Time, d *downloadSink, delay time.Duration, proxyDeadline time.Time) bool {
	remaining := float64(d.release.Size - d.written)
	if remaining <= 0 {
		return false
	}
	elapsed := now.Sub(w.start)
	idle := now.Sub(w.lastByte) >= delay
	if elapsed < 2*delay {
		return idle
	}
	rate := float64(max(0, d.written-w.offset)) / elapsed.Seconds()
	w.start, w.offset = now, d.written
	slow := rate < slowBytesPerSecond && remaining > 4*rate
	if slow && missesDeadline(now, proxyDeadline, remaining, rate) {
		w.behind++
	} else {
		w.behind = 0
	}
	return idle || slow
}

// One budget per path, shared across recovery attempts. Account for up to
// one final partial sample and one buffer in flight in each reader.
type probeBudget struct {
	last               time.Time
	left, spent, limit int64
	attempts, misses   int
}

func (p *probeBudget) begin(now time.Time, delay time.Duration, stalled bool) bool {
	cooldown := delay * (4 << min(p.misses, 4))
	if stalled {
		cooldown = 2 * delay
	}
	if p.attempts >= maxProbes || p.left < sampleBytes+2*readBytes || now.Sub(p.last) < cooldown {
		return false
	}
	p.last = now
	p.attempts++
	p.left -= 2 * readBytes
	// Keep enough for later comparisons even on small delta transfers.
	p.spent, p.limit = 0, max(sampleBytes, p.left/3)
	return true
}

func (p *probeBudget) spend(n int) bool {
	p.left -= int64(n)
	p.spent += int64(n)
	return p.spent < p.limit
}

func (p *probeBudget) overdue(now, deadline time.Time, delay time.Duration, remaining int64) bool {
	elapsed := now.Sub(p.last)
	if elapsed < proxySlowWindows*delay {
		return false
	}
	return missesDeadline(now, deadline, float64(remaining), float64(p.spent)/elapsed.Seconds())
}

func (p *probeBudget) finish(won bool) {
	p.last = time.Now()
	if won {
		p.misses = 0
	} else {
		p.misses++
	}
}

// The second connection may spend longer on DNS/TLS but transfer much faster.
// Give it at most four samples to catch up, only while the gap is shrinking.
type comparison struct {
	data    []byte
	offset  int64
	gap     int64
	samples int
}

func (p *comparison) compare(part chunk, written, total int64) (chunk, bool) {
	if part.err != nil {
		return chunk{}, true
	}
	end := part.offset + int64(len(part.data))
	if p.data == nil {
		p.data = make([]byte, 0, sampleBytes+readBytes)
	}
	if len(p.data) == 0 {
		p.offset = part.offset
	}
	p.data = append(p.data, part.data...)
	if len(p.data) < sampleBytes && end < total {
		return chunk{}, false
	}
	p.samples++
	gap := written - end
	if gap < 0 {
		// Keep the first connection for a small or inconclusive lead.
		if -gap*5 <= int64(len(p.data)) && end < total {
			return chunk{}, true
		}
		return chunk{offset: p.offset, data: p.data}, true
	}
	if p.samples >= 4 || gap > 3*sampleBytes || p.samples > 1 && gap >= p.gap {
		return chunk{}, true
	}
	p.gap, p.data = gap, p.data[:0]
	return chunk{}, false
}

func (d *downloadSink) consume(part chunk) error {
	if part.err != nil {
		if errors.Is(part.err, context.Canceled) || errors.Is(part.err, context.DeadlineExceeded) {
			return errDownloadTimeout
		}
		if part.err == errRangeIgnored {
			return errRangeIgnored
		}
		if part.err == io.EOF && d.written == d.release.Size {
			if hex.EncodeToString(d.digest.Sum(nil)) == d.release.SHA256 {
				return nil
			}
			return errDamaged
		}
		if d.written == d.release.Size || errors.Is(part.err, errDamaged) {
			return errDamaged
		}
		return errInterrupted
	}
	// A server may ignore Range and send a full 200 response.
	if part.offset == 0 && d.written > 0 {
		if d.reset() != nil {
			return errWrite
		}
	}
	if part.offset > d.written {
		return errDamaged
	}
	overlap := d.written - part.offset
	if overlap < int64(len(part.data)) && d.append(part.data[overlap:]) != nil {
		return errWrite
	}
	return nil
}

func (c *Client) receive(ctx context.Context, client *http.Client, d *downloadSink, urls [2]string, index int, budget *probeBudget, preservePrefix bool) (int, error) {
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); wg.Wait() }()
	start := func(i int, probe bool) *stream {
		return c.startStream(ctx, &wg, client, i, urls[i], d.written, d.release.Size, probe || preservePrefix)
	}
	active := start(index, false)
	var spare *stream
	var trial comparison
	var proxyDeadline time.Time
	if c.direct != nil && client == c.http {
		proxyDeadline, _ = ctx.Deadline()
	}
	var window rateWindow
	resetWindow := func() {
		now := time.Now()
		window = rateWindow{start: now, lastByte: now, offset: d.written}
	}
	resetWindow()
	reject := func() {
		spare.cancel()
		spare = nil
		budget.finish(false)
	}
	promote := func() {
		active.cancel()
		active, spare = spare, nil
		budget.finish(true)
		resetWindow()
	}
	delay := max(c.fallbackDelay, time.Millisecond)
	ticker := time.NewTicker(max(time.Millisecond, delay/4))
	defer ticker.Stop()
	for {
		var part chunk
		var ok bool
		select {
		case <-ctx.Done():
			return active.index, ctx.Err()
		case now := <-ticker.C:
			slow := window.slow(now, d, delay, proxyDeadline)
			if slow && window.behind >= proxySlowWindows && budget.attempts > 0 {
				if spare == nil || budget.overdue(now, proxyDeadline, delay, d.release.Size-d.written) {
					return active.index, errProxySlow
				}
			}
			if spare != nil {
				if now.Sub(budget.last) >= 2*c.stallTimeout {
					reject()
				}
				continue
			}
			if slow && budget.begin(now, delay, now.Sub(window.lastByte) >= delay) {
				trial = comparison{data: trial.data[:0]}
				spare = start(1-active.index, true)
			}
			continue
		case part, ok = <-spare.events():
			if !ok || part.err != nil {
				reject()
				continue
			}
			canContinue := budget.spend(len(part.data))
			var decided bool
			part, decided = trial.compare(part, d.written, d.release.Size)
			if !decided && canContinue {
				continue
			}
			if part.data == nil {
				reject()
				continue
			}
			promote()
		case part, ok = <-active.events():
		}
		if ctx.Err() != nil {
			return active.index, ctx.Err()
		}
		if !ok {
			part.err = context.DeadlineExceeded
		}
		err := d.consume(part)
		// If the current stream dies mid-comparison, keep the alternative
		// and its partial sample rather than paying for another handshake.
		if spare != nil && (err == errDownloadTimeout || err == errInterrupted || err == errRangeIgnored) {
			promote()
			if len(trial.data) > 0 {
				if err := d.consume(chunk{offset: trial.offset, data: trial.data}); err != nil {
					return active.index, err
				}
			}
			continue
		}
		if part.err != nil || err != nil {
			return active.index, err
		}
		window.lastByte = time.Now()
	}
}

func (c *Client) downloadPair(ctx context.Context, client *http.Client, d *downloadSink, urls [2]string, budget *probeBudget) error {
	r := d.release
	index := 0
	var failed [2]bool
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		before := d.written
		var source int
		source, err = c.receive(ctx, client, d, urls, index, budget, attempt == 0)
		if err == errProxySlow {
			return errDownloadTimeout
		}
		if err == nil || err == errWrite || ctx.Err() != nil {
			return err
		}
		if err == errDamaged || d.written >= r.Size {
			if d.reset() != nil {
				return errWrite
			}
			// A bad prefix can invalidate a good suffix. Retry the last source cleanly.
			if before > 0 || source != index {
				index = source
				continue
			}
		}
		// If only one host is reachable, use the remaining attempt to
		// resume there. Do not repeat a pair that made no progress.
		failed[source] = d.written <= before && err != errRangeIgnored
		if source != index && failed[source] {
			failed[index] = true
		}
		index = 1 - source
		if failed[index] {
			if failed[source] {
				break
			}
			index = source
		}
	}
	return err
}
