package update

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTransportLab(t *testing.T) {
	root := os.Getenv("YOUYU_UPDATE_FIXTURE")
	read := func(s string) []byte {
		b, e := os.ReadFile(filepath.Join(root, s))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	var cfg struct{ From, PublicKey, Version string }
	if err := json.Unmarshal(read("channel.json"), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.From != "2.4.7" {
		return
	}
	target := "mac-arm64"
	if runtime.GOOS == "windows" {
		target = "windows-x64"
	}
	feed := read("current/latest-" + target + ".json")
	var r Release
	if json.Unmarshal(feed, &r) != nil || !r.Authentic(cfg.PublicKey, target) {
		t.Fatal("full signature")
	}
	p := r.contentFor(cfg.PublicKey, cfg.From)
	if p == nil {
		t.Fatal("content signature")
	}
	patch := read("updates/" + (Delta{SHA256: p.SHA256, Size: p.Size}).filename())
	full := read("current/" + r.Filename())
	old := Release{Target: target, Version: cfg.From}
	app := t.TempDir()
	extractFixture(t, read("previous/"+old.Filename()), app, old)
	for _, speed := range []int{1, 20, 80} {
		for _, mode := range []string{"auto", "full", "slow-device", "slow-full"} {
			if speed != 80 && (mode == "slow-device" || mode == "slow-full") {
				continue
			}
			if speed == 80 && mode == "full" {
				continue
			}
			t.Run(fmt.Sprintf("%d-%s", speed, mode), func(t *testing.T) {
				var requests, total, fullBytes, resumes atomic.Int64
				srv := func(w http.ResponseWriter, q *http.Request) {
					if strings.HasSuffix(q.URL.Path, ".json") {
						w.Write(feed)
						return
					}
					requests.Add(1)
					isFull := !strings.HasSuffix(q.URL.Path, ".yyd")
					d := patch
					rate := speed
					if isFull {
						d = full
						if mode == "slow-full" {
							rate = 1
						}
					}
					var start int
					if q.Header.Get("Range") != "" {
						start = requestOffset(t, q)
						resumes.Add(1)
					}
					w.Header().Set("Content-Length", fmt.Sprint(len(d)-start))
					if start > 0 {
						w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(d)-1, len(d)))
						w.WriteHeader(206)
					}
					begin := time.Now()
					for i := start; i < len(d); {
						end := min(len(d), i+32<<10)
						if wait := time.Until(begin.Add(time.Duration(end-start) * time.Second / time.Duration(rate<<20))); wait > 0 {
							select {
							case <-q.Context().Done():
								return
							case <-time.After(wait):
							}
						}
						n, e := w.Write(d[i:end])
						total.Add(int64(n))
						if isFull {
							fullBytes.Add(int64(n))
						}
						if e != nil {
							return
						}
						i = end
					}
				}
				cache := filepath.Join(t.TempDir(), "private")
				if err := os.Mkdir(cache, 0700); err != nil {
					t.Fatal(err)
				}
				if strings.HasPrefix(mode, "slow-") {
					recordRestore(cache, 64<<20, 8*time.Second)
				}
				c := loopbackClient(t, cfg.PublicKey, target, cfg.From, app, cache, srv)
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
				defer cancel()
				start := time.Now()
				offer, err := c.Check(ctx, cfg.From)
				if err != nil || offer == nil || len(offer.Release().Deltas) != 1 {
					t.Fatal(err)
				}
				o := *offer
				if mode == "full" {
					o = offer.FullOnly()
				}
				f, err := c.Download(ctx, o, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Remove()
				elapsed := time.Since(start)
				got, err := os.ReadFile(f.Path)
				if err != nil {
					t.Fatal(err)
				}
				if f.Content != nil {
					if *p != *f.Content || verifyFile(ctx, f.Path, Release{Size: p.ContentSize, SHA256: p.ContentSHA256}) != nil {
						t.Fatal("wrong tar")
					}
				} else if !bytes.Equal(got, full) {
					t.Fatal("wrong full")
				}
				if mode == "full" && f.Content != nil || (speed == 1 && mode == "auto" || mode == "slow-full") && f.Content == nil {
					t.Fatal("unexpected choice")
				}
				t.Logf("LAB %s %s to %s %s %dMiB/sec content=%t elapsed=%v requests=%d bytes=%d full=%d resumes=%d", target, cfg.From, r.Version, mode, speed, f.Content != nil, elapsed, requests.Load(), total.Load(), fullBytes.Load(), resumes.Load())
			})
		}
	}
}
