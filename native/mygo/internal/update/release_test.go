package update

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/delta"
)

// Optional round trip from the production release scripts. Use an ephemeral
// signing key and two verified public releases, never a user's installation.
func TestReleaseDelivery(t *testing.T) {
	dir := os.Getenv("YOUYU_UPDATE_FIXTURE")
	if dir == "" {
		t.Skip("requires isolated release fixtures")
	}
	var fixture struct{ PublicKey, From, Version string }
	read := func(path string) []byte {
		t.Helper()
		b, e := os.ReadFile(filepath.Join(dir, path))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	if e := json.Unmarshal(read("channel.json"), &fixture); e != nil {
		t.Fatal(e)
	}
	for _, target := range []string{bundle.Mac, bundle.Windows} {
		t.Run(target, func(t *testing.T) {
			feed := read("current/latest-" + target + ".json")
			var desc Release
			if err := json.Unmarshal(feed, &desc); err != nil || desc.Version != fixture.Version || !desc.Authentic(fixture.PublicKey, target) {
				t.Fatal("signed contract", err)
			}
			p := desc.contentFor(fixture.PublicKey, fixture.From)
			fullOnly := target == bundle.Windows && bundle.Newer("2.4.12", fixture.From) && !bundle.Newer("2.4.12", desc.Version)
			old := Release{Version: fixture.From, Target: target}
			if fullOnly {
				if desc.Delta != nil || p != nil {
					t.Fatal("legacy Windows worker must receive a full installer")
				}
			} else if p == nil {
				// A missing descriptor is legitimate only if the independently
				// reconstructed patch exceeds the signing policy.
				if desc.Delta != nil && desc.Delta.From == fixture.From {
					t.Fatal("unexpected legacy patch", fixture.From)
				}
				for _, patch := range desc.Deltas {
					if patch.From == fixture.From {
						t.Fatal("invalid signed content patch", fixture.From)
					}
				}
				patch := filepath.Join(t.TempDir(), "replay.yyd")
				_, err := delta.GenerateContent(t.Context(), target, fixture.From, filepath.Join(dir, "previous", old.Filename()), filepath.Join(dir, "current", desc.Filename()), patch)
				if err != nil {
					t.Fatal(err)
				}
				info, err := os.Stat(patch)
				if err != nil {
					t.Fatal(err)
				}
				if info.Size() <= 16<<20 && info.Size()*4 <= desc.Size*3 {
					t.Fatal("no matching signed content patch", fixture.From, info.Size())
				}
				t.Logf("rebuilt patch exceeds policy: %d bytes for %d-byte package", info.Size(), desc.Size)
				fullOnly = true
			}
			installed := t.TempDir()
			extractFixture(t, read("previous/"+old.Filename()), installed, old)
			full := read("current/" + desc.Filename())
			name, transfer := desc.Filename(), full
			if p != nil {
				name = (Delta{Size: p.Size, SHA256: p.SHA256}).filename()
				transfer = read("updates/" + name)
				if int64(len(transfer)) != p.Size {
					t.Fatal("incorrect patch size")
				}
			}
			cache := filepath.Join(t.TempDir(), "private")
			var fallbackHits atomic.Int32
			var offset int64
			flushed := make(chan struct{})
			markFlushed := sync.OnceFunc(func() { close(flushed) })
			client := func(t *testing.T, base string, expected int64) *Client {
				return loopbackClient(t, fixture.PublicKey, target, fixture.From, base, cache, func(w http.ResponseWriter, q *http.Request) {
					switch {
					case strings.HasSuffix(q.URL.Path, ".json"):
						_, _ = w.Write(feed)
					case strings.HasSuffix(q.URL.Path, "/"+name) && (!fullOnly || base == installed):
						if expected > 0 && q.Header.Get("Range") != fmt.Sprintf("bytes=%d-", expected) {
							t.Error("incorrect range", q.Header.Get("Range"))
						}
						// Even a sub-kilobyte patch must leave a real, incomplete
						// checkpoint before cancellation. A single read can finish it.
						if expected == 0 && base == installed {
							w.Header().Set("Content-Length", fmt.Sprint(len(transfer)))
							if _, err := w.Write(transfer[:min(32<<10, len(transfer)/2)]); err != nil {
								t.Error(err)
								return
							}
							if err := http.NewResponseController(w).Flush(); err != nil {
								t.Error(err)
								return
							}
							markFlushed()
							select {
							case <-q.Context().Done():
							case <-time.After(10 * time.Second):
								t.Error("client did not cancel the partial transfer")
							}
							return
						}
						http.ServeContent(w, q, name, time.Time{}, bytes.NewReader(transfer))
					case strings.HasSuffix(q.URL.Path, "/"+desc.Filename()):
						fallbackHits.Add(1)
						http.ServeContent(w, q, "full", time.Time{}, bytes.NewReader(full))
					default:
						t.Error("unexpected URL", q.URL.Path)
						w.WriteHeader(404)
					}
				})
			}
			first := client(t, installed, 0)
			offer, err := first.Check(t.Context(), fixture.From)
			if err != nil || offer == nil {
				t.Fatal(err)
			}
			if fullOnly {
				if offer.Release().Delta != nil || len(offer.Release().Deltas) != 0 {
					t.Fatal("unexpected patch for full installer")
				}
			} else if len(offer.Release().Deltas) != 1 {
				t.Fatal("expected a single matching content patch")
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f, err := first.Download(ctx, *offer, func(n, total int64) {
				if total != int64(len(transfer)) {
					t.Error("unexpected transfer size", total)
				}
				// A read can finish before Flush returns. Cancel only after the
				// fixture has sent the partial response, keeping the same offset.
				select {
				case <-flushed:
				case <-time.After(10 * time.Second):
					t.Error("partial transfer was not flushed")
				}
				offset = n
				cancel()
			})
			if !errors.Is(err, context.Canceled) || f != nil || offset <= 0 || offset >= int64(len(transfer)) {
				t.Fatal(err, offset)
			}
			resume := client(t, installed, offset)
			offer, err = resume.Check(t.Context(), fixture.From)
			if err != nil || offer == nil {
				t.Fatal(err)
			}
			started := time.Now()
			f, err = resume.Download(t.Context(), *offer, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Remove()
			elapsed := time.Since(started)
			if fullOnly {
				if err = verifyFile(t.Context(), f.Path, desc); err != nil || f.Content != nil || fallbackHits.Load() != 0 {
					t.Fatal("missing authenticated full installer", err)
				}
				installer, err := os.ReadFile(f.Path)
				if err != nil {
					t.Fatal(err)
				}
				extractFixture(t, installer, t.TempDir(), desc)
				t.Logf("%s → %s verified full installer, resumed in %v", fixture.From, desc.Version, elapsed)
			} else {
				if f.Content == nil || *f.Content != *p {
					t.Fatal("missing authenticated content")
				}
				if err = verifyFile(t.Context(), f.Path, Release{Size: p.ContentSize, SHA256: p.ContentSHA256}); err != nil || fallbackHits.Load() != 0 {
					t.Fatal(err, fallbackHits.Load())
				}
				restored := t.TempDir()
				raw, err := os.Open(f.Path)
				if err != nil {
					t.Fatal(err)
				}
				err = errors.Join(bundle.ExtractTar(t.Context(), raw, restored, target, desc.Version), raw.Close())
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("%s → %s %s, %d signed application bytes, resumed and verified in %v", fixture.From, desc.Version, p.Algorithm, p.ContentSize, elapsed)
			}
			bad := client(t, t.TempDir(), 0)
			fallback, err := bad.Download(t.Context(), *offer, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer fallback.Remove()
			if err = verifyFile(t.Context(), fallback.Path, desc); err != nil || fallback.Content != nil || fallbackHits.Load() != 1 {
				t.Fatal(err, fallbackHits.Load())
			}
			t.Logf("resumed at %d of %d, full size %d bytes, incompatible directory used verified full package", offset, len(transfer), len(full))
		})
	}
}

func extractFixture(t *testing.T, raw []byte, dir string, r Release) {
	t.Helper()
	if r.Target == bundle.Windows {
		if tar, found, err := bundle.WindowsPayload(raw); found {
			if err != nil {
				t.Fatal(err)
			}
			if err = bundle.ExtractTar(t.Context(), bytes.NewReader(tar), dir, r.Target, r.Version); err != nil {
				t.Fatal(err)
			}
			return
		}
		start := bytes.Index(raw, []byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 2, 0xff})
		if start <= 0 {
			t.Fatal("no archive")
		}
		src := bytes.NewReader(raw[start:])
		gz, err := gzip.NewReader(src)
		if err != nil {
			t.Fatal(err)
		}
		gz.Multistream(false)
		_, err = io.Copy(io.Discard, gz)
		if err = errors.Join(err, gz.Close()); err != nil {
			t.Fatal(err)
		}
		raw = raw[start : len(raw)-src.Len()]
	}
	if err := bundle.Extract(t.Context(), bytes.NewReader(raw), dir, r.Target, r.Version); err != nil {
		t.Fatal(err)
	}
}
