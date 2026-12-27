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
	"sync/atomic"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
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
			if err := json.Unmarshal(feed, &desc); err != nil || desc.Version != fixture.Version || !desc.Authentic(fixture.PublicKey, target) || !desc.validDelta(fixture.PublicKey, fixture.From) {
				t.Fatal("signed contract", err)
			}
			old := Release{Version: fixture.From, Target: target}
			raw := read("previous/" + old.Filename())
			start := bytes.Index(raw, []byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 2, 0xff})
			if start < 0 {
				t.Fatal("no archive")
			}
			if target == bundle.Windows {
				src := bytes.NewReader(raw[start:])
				gz, e := gzip.NewReader(src)
				if e != nil {
					t.Fatal(e)
				}
				gz.Multistream(false)
				if _, e = io.Copy(io.Discard, gz); e != nil {
					t.Fatal(e)
				}
				if e = gz.Close(); e != nil {
					t.Fatal(e)
				}
				raw = raw[:len(raw)-src.Len()]
			}
			installed := t.TempDir()
			if err := bundle.Extract(t.Context(), bytes.NewReader(raw[start:]), installed, target, fixture.From); err != nil {
				t.Fatal(err)
			}
			full := read("current/" + desc.Filename())
			patch := read("updates/" + desc.Delta.filename())
			cache := filepath.Join(t.TempDir(), "private")
			var fullHits atomic.Int32
			var offset int64
			client := func(t *testing.T, base string, expected int64) *Client {
				return loopbackClient(t, fixture.PublicKey, target, fixture.From, base, cache, func(w http.ResponseWriter, q *http.Request) {
					switch {
					case strings.HasSuffix(q.URL.Path, ".json"):
						_, _ = w.Write(feed)
					case strings.HasSuffix(q.URL.Path, "/"+desc.Delta.filename()):
						if expected > 0 && q.Header.Get("Range") != fmt.Sprintf("bytes=%d-", expected) {
							t.Error("incorrect range", q.Header.Get("Range"))
						}
						// Even a sub-kilobyte patch must leave a real, incomplete
						// checkpoint before cancellation. A single read can finish it.
						if expected == 0 && base == installed {
							w.Header().Set("Content-Length", fmt.Sprint(len(patch)))
							_, _ = w.Write(patch[:min(32<<10, len(patch)/2)])
							if err := http.NewResponseController(w).Flush(); err != nil {
								t.Error(err)
								return
							}
							select {
							case <-q.Context().Done():
							case <-time.After(10 * time.Second):
								t.Error("client did not cancel the partial transfer")
							}
							return
						}
						http.ServeContent(w, q, "patch", time.Time{}, bytes.NewReader(patch))
					case strings.HasSuffix(q.URL.Path, "/"+desc.Filename()):
						fullHits.Add(1)
						http.ServeContent(w, q, "full", time.Time{}, bytes.NewReader(full))
					default:
						t.Error("unexpected URL", q.URL.Path)
						w.WriteHeader(404)
					}
				})
			}
			first := client(t, installed, 0)
			offer, err := first.Check(t.Context(), fixture.From)
			if err != nil || offer == nil || offer.Release().Delta == nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f, err := first.Download(ctx, *offer, func(n, total int64) {
				if total != int64(len(patch)) {
					t.Error("did not select patch")
				}
				offset = n
				cancel()
			})
			if !errors.Is(err, context.Canceled) || f != nil || offset <= 0 || offset >= desc.Delta.Size {
				t.Fatal(err, offset)
			}
			resume := client(t, installed, offset)
			offer, err = resume.Check(t.Context(), fixture.From)
			if err != nil || offer == nil {
				t.Fatal(err)
			}
			f, err = resume.Download(t.Context(), *offer, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Remove()
			if err = verifyFile(t.Context(), f.Path, desc); err != nil || fullHits.Load() != 0 {
				t.Fatal(err, fullHits.Load())
			}
			bad := client(t, t.TempDir(), 0)
			fallback, err := bad.Download(t.Context(), *offer, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer fallback.Remove()
			if err = verifyFile(t.Context(), fallback.Path, desc); err != nil || fullHits.Load() != 1 {
				t.Fatal(err, fullHits.Load())
			}
			t.Logf("resumed delta at %d of %d, restored %d bytes, incompatible directory used verified full package", offset, len(patch), len(full))
		})
	}
}
