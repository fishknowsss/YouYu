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
	slowBytesPerSecond = 1 << 20
)

var (
	errDamaged         = errors.New("更新文件不完整或已损坏")
	errDownloadTimeout = errors.New("下载更新超时，请稍后重试")
	errWrite           = errors.New("无法写入更新目录")
	errRangeIgnored    = errors.New("更新来源不支持断点续传")
	errInterrupted     = errors.New("更新下载中断，请重试")
)

// File owns a private temporary directory until handed to the installer.
type File struct {
	Content *ContentDelta
	Path    string
	dir     string
}

func (f *File) Remove() error { return os.RemoveAll(f.dir) }

type downloadSink struct {
	sample            *methodSample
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
	var start time.Time
	if d.sample != nil {
		start = time.Now()
	}
	if _, err := d.f.Write(data); err != nil {
		return errWrite
	}
	d.digest.Write(data)
	d.written += int64(len(data))
	if d.sample != nil {
		done := time.Now()
		d.sample.local += done.Sub(start)
		if d.sample.switchToFull(done, d.written, d.release.Size) {
			return errTryFull
		}
		if d.written >= 2*sampleBytes {
			d.sample = nil
		}
	}
	if d.report != nil && d.written > d.reported && d.written < d.release.Size && time.Since(d.last) >= 150*time.Millisecond {
		d.reported = d.written
		d.last = time.Now()
		d.report(d.written, d.release.Size)
	}
	return nil
}

type chunk struct {
	offset  int64
	restart bool
	data    []byte
	err     error
}

type stream struct {
	index  downloadRoute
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
func (c *Client) startStream(ctx context.Context, wg *sync.WaitGroup, client *http.Client, index downloadRoute, addr string, offset, total int64, requireRange bool) *stream {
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
	restart := false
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
		restart = offset > 0
		offset = 0
	}
	encoding := res.Header.Get("Content-Encoding")
	if (res.ContentLength >= 0 && res.ContentLength != total-offset) || (encoding != "" && encoding != "identity") {
		return errDamaged
	}
	send := func(data []byte) bool {
		select {
		case s.chunks <- chunk{offset: offset, data: data, restart: restart}:
			restart = false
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
}

// Include the handshake and idle intervals. Don't spend bandwidth on
// another request when a healthy transfer will finish shortly.
func (w *rateWindow) slow(now time.Time, d *downloadSink, delay time.Duration, retry bool) bool {
	remaining := float64(d.release.Size - d.written)
	if remaining <= 0 {
		return false
	}
	idle := now.Sub(w.lastByte) >= delay
	elapsed := now.Sub(w.start)
	if elapsed < 2*delay && (!retry || elapsed < delay/2) {
		return idle
	}
	rate := float64(max(0, d.written-w.offset)) / elapsed.Seconds()
	w.start, w.offset = now, d.written
	return idle || rate < slowBytesPerSecond && remaining > 7*rate
}

// One budget per asset, shared across recovery attempts. Account for up to
// one final partial sample and one buffer in flight in each reader.
type probeBudget struct {
	last               time.Time
	left, spent, limit int64
	attempts, misses   int
	sourceFirst        bool
	noResponse         bool
}

func (p *probeBudget) begin(now time.Time, delay time.Duration, stalled bool) bool {
	cooldown := delay * (4 << min(p.misses, 4))
	// A failed connection with no payload leaves room for a different
	// source on the next slow sample, without spending a second full window.
	if p.noResponse {
		cooldown = delay / 2
	} else if stalled {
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

func (p *probeBudget) finish(won bool) {
	p.last = time.Now()
	p.noResponse = false
	if won {
		p.misses = 0
		p.sourceFirst = false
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
	extend  bool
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
	if (len(p.data) < sampleBytes || p.extend && len(p.data) < 2*sampleBytes) && end < total {
		return chunk{}, false
	}
	p.samples++
	gap := written - end
	if gap < 0 {
		// A small first lead may just be the end of the TLS ramp-up.
		// Keep the overlapping bytes until the second sample can settle it.
		if -gap*5 <= int64(len(p.data)) && end < total {
			if !p.extend && p.samples == 1 {
				p.extend = true
				return chunk{}, false
			}
			return chunk{}, true
		}
		return chunk{offset: p.offset, data: p.data}, true
	}
	if p.samples >= 4 || gap > 3*sampleBytes || p.samples > 1 && gap >= p.gap {
		return chunk{}, true
	}
	p.extend = false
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
	if part.restart {
		if d.reset() != nil {
			return errWrite
		}
	}
	if part.offset > d.written {
		return errDamaged
	}
	overlap := d.written - part.offset
	if overlap < int64(len(part.data)) {
		if err := d.append(part.data[overlap:]); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) receive(ctx context.Context, d *downloadSink, urls [2]string, index downloadRoute, budget *probeBudget, preservePrefix bool) (downloadRoute, error) {
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); wg.Wait() }()
	start := func(i downloadRoute, probe bool) *stream {
		return c.startStream(ctx, &wg, i.client(c), i, urls[i&otherSource], d.written, d.release.Size, probe || preservePrefix)
	}
	active := start(index, false)
	var spare *stream
	var trial comparison
	var window rateWindow
	var initialOffset int64
	resetWindow := func() {
		now := time.Now()
		initialOffset = d.written
		window = rateWindow{start: now, lastByte: now, offset: d.written}
	}
	resetWindow()
	reject := func() {
		spare.cancel()
		spare = nil
		budget.finish(false)
		budget.noResponse = c.direct != nil && budget.spent == 0 && budget.attempts <= 2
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
			slow := window.slow(now, d, delay, budget.noResponse)
			// An early trickle shouldn't postpone a path comparison for a
			// second full interval. Only spend this sample on a sizeable tail.
			if !slow && c.direct != nil && budget.attempts == 0 && d.release.Size-d.written >= 1<<20 {
				elapsed := now.Sub(window.start)
				slow = elapsed >= delay && float64(d.written-window.offset) < (64<<10)*elapsed.Seconds()
			}
			if spare != nil {
				if now.Sub(budget.last) >= 2*c.stallTimeout {
					reject()
				}
				continue
			}
			stalled := now.Sub(window.lastByte) >= delay
			if slow && budget.begin(now, delay, stalled) {
				trial = comparison{data: trial.data[:0]}
				next := c.challenger(active.index, budget, stalled && d.written > initialOffset, d.release.Size-d.written)
				if (next^active.index)&otherPath != 0 {
					budget.limit = min(budget.left-readBytes, 2*sampleBytes+readBytes)
				}
				spare = start(next, true)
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
