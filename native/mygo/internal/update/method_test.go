package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func contentOffer(t *testing.T, full, patch []byte) (string, Release) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(b []byte) string { return base64.StdEncoding.EncodeToString(ed25519.Sign(key, b)) }
	r := Release{Target: bundle.Windows, Version: "2.4.13", SHA256: fmt.Sprintf("%x", sha256.Sum256(full)), Size: int64(len(full))}
	r.URL = releases + "/download/v" + r.Version + "/" + r.Filename()
	r.Signature = sign(r.signedBytes())
	for _, from := range []string{"2.4.12", "2.4.11", "2.4.10"} {
		p := ContentDelta{From: from, Size: int64(len(patch)), SHA256: fmt.Sprintf("%x", sha256.Sum256(patch)), ContentSize: 64 << 20, ContentSHA256: strings.Repeat("c", 64), Algorithm: "add"}
		p.Signature = sign(r.contentBytes(p))
		r.Deltas = append(r.Deltas, p)
	}
	return base64.StdEncoding.EncodeToString(pub), r
}

func TestOnlyMatchingSignedContent(t *testing.T) {
	full, patch := make([]byte, 4096), make([]byte, 512)
	key, r := contentOffer(t, full, patch)
	const from = "2.4.10"
	offer, err := VerifyOffer(r, key, r.Target, from)
	if err != nil || len(offer.Release().Deltas) != 1 || offer.Release().Deltas[0] != r.Deltas[2] {
		t.Fatal("wrong direct update", err)
	}
	copy := offer.Release()
	copy.Deltas[0].Algorithm = "copy"
	if offer.Release().Deltas[0].Algorithm != "add" || len(offer.FullOnly().Release().Deltas) != 0 {
		t.Fatal("mutable offer")
	}
	for _, mode := range []string{"duplicate", "wrong-type", "tampered", "unsupported", "unavailable", "corrupt", "bad-base", "bad-full"} {
		t.Run(mode, func(t *testing.T) {
			input := r
			input.Deltas = append([]ContentDelta(nil), r.Deltas...)
			try := false
			switch mode {
			case "duplicate":
				input.Deltas[0] = input.Deltas[2]
			case "tampered":
				input.Deltas[2].Algorithm = "copy"
			case "unsupported":
				input.Deltas = input.Deltas[:2]
			case "wrong-type":
			default:
				try = true
			}
			b, _ := json.Marshal(input)
			if mode == "wrong-type" {
				b = bytes.Replace(b, []byte(`"deltas":`), []byte(`"deltas":"bad","ignored":`), 1)
			}
			var patches atomic.Int32
			c := loopbackClient(t, key, r.Target, from, t.TempDir(), filepath.Join(t.TempDir(), "private"), func(w http.ResponseWriter, q *http.Request) {
				switch {
				case strings.HasSuffix(q.URL.Path, ".json"):
					w.Write(b)
				case strings.HasSuffix(q.URL.Path, ".yyd"):
					patches.Add(1)
					if mode == "unavailable" {
						w.WriteHeader(404)
						return
					}
					if mode == "corrupt" {
						w.Write(bytes.Repeat([]byte{1}, len(patch)))
						return
					}
					w.Write(patch)
				default:
					if mode == "bad-full" {
						w.Write(bytes.Repeat([]byte{1}, len(full)))
						return
					}
					w.Write(full)
				}
			})
			o, e := c.Check(t.Context(), from)
			if e != nil || o == nil {
				t.Fatal("optional metadata hid full offer", e)
			}
			f, e := c.Download(t.Context(), *o, nil)
			if f != nil {
				defer f.Remove()
			}
			if (patches.Load() > 0) != try {
				t.Fatal("unexpected patch request", patches.Load())
			}
			if mode == "bad-full" {
				if f != nil || e == nil {
					t.Fatal("corrupt fallback accepted")
				}
				return
			}
			if e != nil || f == nil || f.Content != nil || verifyFile(t.Context(), f.Path, r) != nil {
				t.Fatal("full fallback", e)
			}
		})
	}
}

func TestMethodTimingAndCheckpoints(t *testing.T) {
	const full = 32 << 20
	const patch = 3 << 20
	cache := filepath.Join(t.TempDir(), "cache")
	if err := os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	recordRestore(cache, 64<<20, 3*time.Second)
	start := time.Now()
	s := methodSample{start: start, full: full, content: 64 << 20, history: recentRestore(cache)}
	if s.history == 0 || s.switchToFull(start.Add(time.Second), methodBytes, patch) || !s.switchToFull(start.Add(time.Millisecond*5), methodBytes, patch) {
		t.Fatal("speed estimate", s)
	}
	s.history = time.Millisecond
	if s.switchToFull(start.Add(time.Millisecond*5), methodBytes, patch) {
		t.Fatal("ignored fast local restore")
	}
	if err := os.Chtimes(filepath.Join(cache, restoreHint), start, start.Add(-91*24*time.Hour)); err != nil || recentRestore(cache) != 0 {
		t.Fatal("stale restore time", err)
	}
	key, r := contentOffer(t, make([]byte, full), make([]byte, patch))
	c := New(key, r.Target).ForInstallation("2.4.10", t.TempDir(), cache)
	defer c.Close()
	if c.patchFor(r).sample(cache) == nil {
		t.Fatal("fresh plan")
	}
	checkpoint := func(n int64) {
		p, e := openResume(t.Context(), cache, r)
		if e != nil {
			t.Fatal(e)
		}
		if e = errors.Join(p.file.Truncate(n), p.close(true)); e != nil {
			t.Fatal(e)
		}
	}
	checkpoint(100)
	if plan := c.patchFor(r); plan.patch == nil || plan.sample(cache) != nil {
		t.Fatal("small fallback prefix forced full or probed twice")
	}
	checkpoint(full - 123)
	if c.patchFor(r).patch != nil {
		t.Fatal("ignored near-complete installer")
	}
}

func TestConfirmedFullOrResumePatch(t *testing.T) {
	full := bytes.Repeat([]byte("full"), 1<<20)
	patch := bytes.Repeat([]byte("diff"), 1<<19)
	key, r := contentOffer(t, full, patch)
	for _, fast := range []bool{true, false} {
		t.Run(fmt.Sprint(fast), func(t *testing.T) {
			cache := filepath.Join(t.TempDir(), "private")
			if e := os.Mkdir(cache, 0700); e != nil {
				t.Fatal(e)
			}
			recordRestore(cache, 64<<20, 6*time.Second)
			var resumed, attempt atomic.Bool
			c := loopbackClient(t, key, r.Target, "2.4.10", t.TempDir(), cache, func(w http.ResponseWriter, q *http.Request) {
				if strings.HasSuffix(q.URL.Path, ".yyd") {
					if q.Header.Get("Range") != "" && requestOffset(t, q) >= methodBytes {
						resumed.Store(true)
					}
					http.ServeContent(w, q, "patch", time.Time{}, bytes.NewReader(patch))
					return
				}
				if !attempt.Swap(true) && !fast {
					<-q.Context().Done()
					return
				}
				http.ServeContent(w, q, "full", time.Time{}, bytes.NewReader(full))
			})
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			f, e := c.Download(ctx, Offer{r}, nil)
			if e != nil {
				t.Fatal(e)
			}
			defer f.Remove()
			if !attempt.Load() || resumed.Load() == fast || verifyFile(t.Context(), f.Path, r) != nil {
				t.Fatal("full transfer or resume", attempt.Load(), resumed.Load())
			}
		})
	}
}
