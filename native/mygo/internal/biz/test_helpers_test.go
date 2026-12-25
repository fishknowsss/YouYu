package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

type privateNetwork struct {
	PlatformAdapter
	claims     atomic.Int32
	rebound    atomic.Int32
	failRebind atomic.Bool
}

func (*privateNetwork) ReadSecretKey(string, bool) ([]byte, error) {
	return make([]byte, 32), nil
}

func testPlatform() *privateNetwork {
	return &privateNetwork{PlatformAdapter: NewDefaultPlatformAdapter("")}
}

func (p *privateNetwork) EnableSystemProxy(context.Context, string, int) error {
	p.claims.Add(1)
	return nil
}

func (p *privateNetwork) RebindSystemProxy(_ context.Context, _ string, port int) error {
	if p.failRebind.Swap(false) {
		return fmt.Errorf("系统代理暂不可用")
	}
	p.rebound.Store(int32(port))
	return nil
}

func (*privateNetwork) RestoreSystemProxy(context.Context, string) error { return nil }
func (*privateNetwork) WatchNetwork(ctx context.Context, _ func(string)) error {
	<-ctx.Done()
	return nil
}

var liveCoreDir = os.Getenv("YOUYU_MIHOMO_DIR")
var liveCoreDigest = sync.OnceValues(func() (string, error) {
	dir := liveCoreDir
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("expected absolute resource path")
	}
	data, err := os.ReadFile(filepath.Join(dir, "YouYu.json"))
	if !os.IsNotExist(err) {
		if err != nil {
			return "", err
		}
		var manifest struct {
			CoreSHA256 string `json:"coreSha256"`
		}
		if json.Unmarshal(data, &manifest) != nil || len(manifest.CoreSHA256) != sha256.Size*2 {
			return "", fmt.Errorf("invalid test build metadata")
		}
		return manifest.CoreSHA256, nil
	}
	binary := "mihomo"
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	f, err := os.Open(filepath.Join(dir, binary))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
})

func requireLiveCore(t testing.TB) (string, string) {
	t.Helper()
	if liveCoreDir == "" {
		t.Skip("requires the packaged offline core")
	}
	digest, err := liveCoreDigest()
	if err != nil {
		t.Fatal(err)
	}
	return liveCoreDir, digest
}

func realCore(t testing.TB, _ string) (*Service, *privateNetwork) {
	t.Helper()
	resources, digest := requireLiveCore(t)
	platform := &privateNetwork{PlatformAdapter: NewDefaultPlatformAdapter(resources)}
	s, err := NewService(Options{Platform: platform, DataDir: t.TempDir(), ResourcesDir: resources, MihomoSHA256: digest, AppVersion: "2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s, platform
}

func cloudTestService(t *testing.T, dir, _ string) *Service {
	t.Helper()
	svc, err := NewService(Options{Platform: testPlatform(), DataDir: dir, ResourcesDir: t.TempDir(), AppVersion: "2.3.11"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Error(err)
		}
	})
	return svc
}

type countController struct {
	http.RoundTripper
	calls  atomic.Int32
	writes atomic.Int32
}

func (c *countController) RoundTrip(req *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		c.writes.Add(1)
	}
	return c.RoundTripper.RoundTrip(req)
}

func callSnapshot(t *testing.T, svc *Service, method, args string) AppSnapshot {
	t.Helper()
	raw, err := svc.Dispatch(context.Background(), method, []byte(args))
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	var snap AppSnapshot
	if err = json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	return snap
}
