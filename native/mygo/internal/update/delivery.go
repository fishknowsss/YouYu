package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/delta"
)

type Delta struct {
	From      string `json:"from"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

// Separate from the v2 signature so every existing client can still authenticate the full package.
func (r Release) deltaBytes() []byte {
	p := r.Delta
	return fmt.Appendf(nil, "YouYu Desktop Delta v1\n%s\n%s\n%s\n%s\n%d\n%s\n", p.From, r.Version, r.Target, r.SHA256, p.Size, p.SHA256)
}

func (r Release) validDelta(key, current string) bool {
	p := r.Delta
	if p == nil || !bundle.DesktopVersion(current) || p.From != current || !bundle.Newer(r.Version, current) ||
		p.Size < 1 || p.Size > 16<<20 || p.Size*4 > r.Size*3 || !bundle.Digest(p.SHA256) {
		return false
	}
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(p.Signature)
	return err == nil && ed25519.Verify(pub, r.deltaBytes(), sig)
}

func (p Delta) filename() string { return fmt.Sprintf("%s-%d.yyd", p.SHA256, p.Size) }

func (r Release) patchURLs() [2]string {
	path := "/updates/" + r.Delta.filename()
	return [2]string{"https://youyu.fishknowsss.com" + path, "https://fishknowsss.github.io/YouYu" + path}
}

// Only the desktop host supplies installation and cache paths. Neither comes from metadata or IPC.
func (c *Client) ForInstallation(current, dir, cache string) *Client {
	c.current, c.installedDir, c.cacheDir = current, dir, cache
	return c
}

func (c *Client) CanResume(offer Offer) bool {
	r := offer.release
	if c.cacheDir == "" || !r.Authentic(c.publicKey, c.target) {
		return false
	}
	if hasPartial(c.cacheDir, r) {
		return true
	}
	return c.patchFor(r).saved > 0
}

// Size the attempt for a steady 8 KiB/s with time to apply the patch.
// A stalled or invalid response still fails early, and a quarter of the
// original task budget remains available for a full download.
func deltaTimeout(ctx context.Context, size int64) time.Duration {
	budget := min(10*time.Minute, max(5*time.Minute, time.Duration(size)*time.Second/(8<<10)+30*time.Second))
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)*3/4)
	}
	return budget
}

func (c *Client) Download(ctx context.Context, offer Offer, progress func(int64, int64)) (*File, error) {
	if err := c.routeError(); err != nil {
		return nil, err
	}
	r := offer.release
	if !r.Authentic(c.publicKey, c.target) || c.current != "" && (!bundle.ValidVersion(c.current) || !bundle.Newer(r.Version, c.current)) {
		return nil, errors.New("没有可用的更新")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := newDownloadDir()
	if err != nil {
		return nil, errors.New("无法创建更新目录")
	}
	dirID, err := temporaryInfo(dir)
	if err != nil {
		return nil, errWrite
	}
	dest := &File{Path: filepath.Join(dir, r.Filename()), dir: dir, dirID: dirID}
	keep := false
	defer func() {
		if !keep {
			_ = dest.Remove()
		}
	}()
	if c.cacheDir != "" {
		// Fail before downloading if finish cannot open this staging directory.
		stage, err := resumeDir(dir, false)
		if err != nil {
			return nil, errWrite
		}
		stage.Close()
	}
	urls := [2]string{downloadMirror + "/v" + r.Version + "/" + r.Filename(), r.URL}
	plan := c.patchFor(r)
	if plan.patch != nil {
		patchCtx, stop := context.WithTimeout(ctx, deltaTimeout(ctx, plan.patch.Size))
		defer stop()
		sample := plan.sample(c.cacheDir)
		err = c.tryDelta(patchCtx, r, plan, dest, progress, sample)
		if errors.Is(err, errTryFull) && ctx.Err() == nil {
			// Retain the signed patch prefix. Only switch to the larger file if
			// its own route confirms the predicted advantage.
			err = c.tryFastFull(patchCtx, r, urls, dest.Path, progress, sample)
			if err != nil && patchCtx.Err() == nil && !errors.Is(err, errResumeBusy) {
				err = c.tryDelta(patchCtx, r, plan, dest, progress, nil)
			}
		}
		stop()
		if err == nil {
			ready, e := dest.ready()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			keep = e == nil
			return ready, e
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, errResumeBusy) {
			return nil, err
		}
		if progress != nil {
			progress(0, r.Size)
		}
	}
	if err = c.transfer(ctx, r, urls, dest.Path, progress, nil); err != nil {
		return nil, err
	}
	ready, err := dest.ready()
	keep = err == nil
	return ready, err
}

func (c *Client) tryDelta(ctx context.Context, r Release, plan patchPlan, dest *File, progress func(int64, int64), sample *methodSample) error {
	p := plan.patch
	patch := filepath.Join(dest.dir, "update.yyd")
	asset := Release{Target: r.Target, Version: r.Version, Size: p.Size, SHA256: p.SHA256}
	if err := c.transfer(ctx, asset, (Release{Delta: p}).patchURLs(), patch, progress, sample); err != nil {
		return err
	}
	patchID, e := temporaryInfo(patch)
	if e != nil {
		return errWrite
	}
	defer removeTemporary(patch, patchID)
	if info := plan.content; info != nil {
		file := filepath.Join(dest.dir, "application.tar")
		started := time.Now()
		if err := delta.ApplyContent(ctx, r.Target, p.From, c.installedDir, patch, file, info.ContentSize, info.Algorithm); err != nil {
			return err
		}
		if err := verifyOutput(ctx, file, Release{Size: info.ContentSize, SHA256: info.ContentSHA256}); err != nil {
			return err
		}
		recordRestore(c.cacheDir, info.ContentSize, time.Since(started))
		dest.Content, dest.Path = info, file
		return nil
	}
	if err := delta.Apply(ctx, r.Target, p.From, c.installedDir, patch, dest.Path, r.Size); err != nil {
		return err
	}
	return verifyOutput(ctx, dest.Path, r)
}

func verifyOutput(ctx context.Context, path string, r Release) error {
	created, err := temporaryInfo(path)
	if err != nil {
		return errWrite
	}
	if err = verifyFile(ctx, path, r); err != nil {
		_ = removeTemporary(path, created)
	}
	return err
}

func verifyFile(ctx context.Context, path string, r Release) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != r.Size {
		return errDamaged
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, r.Size+1))
	if err != nil || n != r.Size || hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		return errDamaged
	}
	return ctx.Err()
}

// A checkpoint is only a prefix. Its contents are never trusted as proof of completion.
func (d *downloadSink) restore(ctx context.Context) error {
	n, err := d.f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	if n > d.release.Size {
		return d.reset()
	}
	if _, err = d.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	for d.written < n {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		count, err := io.CopyN(d.digest, d.f, min(1<<20, n-d.written))
		if err != nil {
			return err
		}
		d.written += count
	}
	if n == d.release.Size && hex.EncodeToString(d.digest.Sum(nil)) != d.release.SHA256 {
		return d.reset()
	}
	if d.report != nil && n < d.release.Size {
		d.last, d.reported = time.Now(), n
		d.report(n, d.release.Size)
	}
	return nil
}

func (c *Client) transfer(ctx context.Context, r Release, urls [2]string, dest string, progress func(int64, int64), sample *methodSample) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	d := &downloadSink{digest: sha256.New(), release: r, report: progress}
	var partial *partialFile
	if c.cacheDir != "" {
		var err error
		partial, err = openResume(ctx, c.cacheDir, r)
		if errors.Is(err, errResumeBusy) {
			return err
		}
		if ctx.Err() != nil && partial == nil {
			return ctx.Err()
		}
	}
	if partial != nil {
		defer partial.close(true)
		d.f = partial.file
		if err := d.restore(ctx); err != nil {
			_ = partial.close(ctx.Err() != nil)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			partial = nil
			d.digest.Reset()
			d.written = 0
		}
	}
	if partial == nil {
		f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return errWrite
		}
		d.f = f
	}
	var err error
	if d.written < r.Size {
		if partial != nil && d.written == 0 && sample != nil {
			d.sample = sample
			sample.start = time.Now()
		}
		err = c.fetch(ctx, d, urls)
	}
	if partial == nil {
		created, _ := d.f.Stat()
		if closeErr := d.f.Close(); closeErr != nil && err == nil {
			err = errWrite
		}
		if (err != nil || ctx.Err() != nil) && created != nil {
			// Windows may publish the final write time only on close.
			if closed, e := temporaryInfo(dest); e == nil && os.SameFile(created, closed) && created.Size() == closed.Size() {
				_ = removeTemporary(dest, closed)
			}
		}
	} else if err != nil || ctx.Err() != nil {
		_ = partial.close(!errors.Is(err, errDamaged) && d.written > 0)
	} else {
		if err = partial.finish(dest); err != nil {
			return errWrite
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if progress != nil {
		progress(r.Size, r.Size)
	}
	return nil
}
