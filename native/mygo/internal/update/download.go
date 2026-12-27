package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	sampleBytes        = 192 << 10
	slowBytesPerSecond = 1 << 20
)

var (
	errDamaged         = errors.New("更新文件不完整或已损坏")
	errDownloadTimeout = errors.New("下载更新超时，请稍后重试")
	errWrite           = errors.New("无法写入更新目录")
	errInterrupted     = errors.New("更新下载中断，请重试")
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
func (c *Client) startStream(ctx context.Context, wg *sync.WaitGroup, client *http.Client, index int, addr string, offset, total int64) *stream {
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
		err := s.read(ctx, client, addr, offset, total, func() { timer.Reset(c.stallTimeout) })
		select {
		case s.chunks <- chunk{err: err}:
		case <-ctx.Done():
		}
	})
	return s
}

func (s *stream) read(ctx context.Context, client *http.Client, addr string, offset, total int64, touch func()) error {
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
	var buffers [2][32 << 10]byte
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

// A sample is useful only if the initial source is stalling or would take
// several more seconds. A fast or nearly finished download stays single-source.
type rateWindow struct {
	start, lastByte time.Time
	offset          int64
}

func (w *rateWindow) slow(now time.Time, d *downloadSink, delay time.Duration) bool {
	if d.written >= d.release.Size {
		return false
	}
	if now.Sub(w.lastByte) >= delay {
		return true
	}
	elapsed := now.Sub(w.start)
	if elapsed < 2*delay {
		return false
	}
	rate := float64(d.written-w.offset) / elapsed.Seconds()
	w.start, w.offset = now, d.written
	return rate < slowBytesPerSecond && float64(d.release.Size-d.written) > rate*4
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
		p.data = make([]byte, 0, sampleBytes+(32<<10))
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

func (c *Client) receive(ctx context.Context, client *http.Client, d *downloadSink, urls [2]string, index int, probe bool) (int, error) {
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(ctx)
	defer func() { cancel(); wg.Wait() }()
	start := func(i int) *stream {
		return c.startStream(ctx, &wg, client, i, urls[i], d.written, d.release.Size)
	}
	active := start(index)
	var trial comparison
	var spare *stream
	now := time.Now()
	window := rateWindow{now, now, d.written}
	var tick <-chan time.Time
	if probe {
		ticker := time.NewTicker(max(time.Millisecond, c.fallbackDelay/4))
		defer ticker.Stop()
		tick = ticker.C
	}
	for {
		var part chunk
		var ok bool
		select {
		case <-ctx.Done():
			return active.index, ctx.Err()
		case now := <-tick:
			if window.slow(now, d, c.fallbackDelay) {
				tick = nil
				spare = start(1 - index)
			}
			continue
		case part, ok = <-spare.events():
			if ok {
				var decided bool
				part, decided = trial.compare(part, d.written, d.release.Size)
				if !decided {
					continue
				}
			}
			if !ok || part.data == nil {
				spare.cancel()
				spare = nil
				continue
			}
			active.cancel()
			active, spare = spare, nil
		case part, ok = <-active.events():
		}
		if ctx.Err() != nil {
			return active.index, ctx.Err()
		}
		if !ok {
			part.err = context.DeadlineExceeded
		}
		err := d.consume(part)
		// An in-flight alternative can continue immediately when the first
		// connection drops, even if its sample is not yet complete.
		if spare != nil && (err == errDownloadTimeout || err == errInterrupted) {
			active, spare = spare, nil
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

func (c *Client) downloadPair(ctx context.Context, client *http.Client, d *downloadSink) error {
	r := d.release
	urls := [2]string{downloadMirror + "/v" + r.Version + "/" + r.Filename(), r.URL}
	index := 0
	var failed [2]bool
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		before := d.written
		var source int
		source, err = c.receive(ctx, client, d, urls, index, attempt == 0)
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
		failed[source] = d.written <= before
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

// Download accepts only a verified offer. Staging cannot begin until the exact
// signed length and full-file digest have been checked, even after resuming.
func (c *Client) Download(ctx context.Context, offer Offer, progress func(int64, int64)) (*File, error) {
	r := offer.release
	if !r.Authentic(c.publicKey, c.target) {
		return nil, errors.New("没有可用的更新")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "YouYu-update-")
	if err != nil {
		return nil, errors.New("无法创建更新目录")
	}
	dest := &File{Path: filepath.Join(dir, r.Filename()), dir: dir}
	keep := false
	defer func() {
		if !keep {
			_ = dest.Remove()
		}
	}()
	f, err := os.OpenFile(dest.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, errWrite
	}
	d := &downloadSink{f: f, digest: sha256.New(), release: r, report: progress}
	if c.direct == nil {
		err = c.downloadPair(ctx, c.http, d)
	} else {
		// Keep the proxy first, but reserve time for direct recovery if both
		// proxied routes deliver too little data to finish before the deadline.
		proxy, stop := withSubBudget(ctx, 5*time.Minute, true)
		err = c.downloadPair(proxy, c.http, d)
		stop()
		if err != nil && err != errWrite && ctx.Err() == nil {
			err = c.downloadPair(ctx, c.direct, d)
		}
	}
	closeErr := f.Close()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, errWrite
	}
	if progress != nil {
		progress(r.Size, r.Size)
	}
	keep = true
	return dest, nil
}
