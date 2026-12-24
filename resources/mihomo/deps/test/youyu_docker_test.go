package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/moby/moby/api/types/container"
)

func TestYouYuDocker(t *testing.T) {
	const name = "fixture"
	id := "sha256:" + strings.Repeat("a", 64)
	for _, failAt := range []string{"success", "image", "create", "start", "logs"} {
		t.Run(failAt, func(t *testing.T) {
			var created, started, logged, removed atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := r.URL.Path
				switch {
				case path == "/_ping":
					w.Header().Set("API-Version", "1.57")
				case strings.HasSuffix(path, "/containers/create"):
					created.Add(1)
					var cfg container.Config
					if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil || cfg.Image != id || r.URL.Query().Get("name") != name || len(cfg.ExposedPorts) != 2 {
						t.Error("invalid create request", err)
					}
					if failAt == "create" {
						http.Error(w, "create failed", 500)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(201)
					_, _ = w.Write([]byte(`{"Id":"fixture-id"}`))
				case strings.HasSuffix(path, "/containers/fixture-id/start"):
					started.Add(1)
					if failAt == "start" {
						http.Error(w, "start failed", 500)
						return
					}
					w.WriteHeader(204)
				case strings.HasSuffix(path, "/containers/fixture-id/logs"):
					logged.Add(1)
					if failAt == "logs" {
						http.Error(w, "read failed", 500)
					}
				case r.Method == "DELETE" && strings.HasSuffix(path, "/containers/fixture-id") && r.URL.Query().Get("force") == "1":
					removed.Add(1)
					w.WriteHeader(204)
				default:
					t.Errorf("unexpected Docker request %s %s", r.Method, path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			for _, key := range []string{"DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH", "DOCKER_API_VERSION"} {
				t.Setenv(key, "")
			}
			t.Setenv("DOCKER_HOST", "tcp://"+server.Listener.Addr().String())
			t.Setenv("MIHOMO_IMAGE_FIXTURE", id)
			if failAt == "image" {
				t.Setenv("MIHOMO_IMAGE_FIXTURE", "unverified:latest")
			}
			got, err := startContainer(&container.Config{Image: "IMAGE_FIXTURE", ExposedPorts: defaultExposedPorts}, &container.HostConfig{NetworkMode: "none"}, name)
			if failAt == "success" {
				if err != nil || got != "fixture-id" {
					t.Fatal(got, err)
				}
				if err := cleanContainer(got); err != nil {
					t.Fatal(err)
				}
			} else if err == nil || got != "" {
				t.Fatal("failure accepted", got, err)
			}
			want := map[string][4]int32{"success": {1, 1, 1, 1}, "image": {}, "create": {1, 0, 0, 0}, "start": {1, 1, 0, 1}, "logs": {1, 1, 1, 1}}
			if counts := [4]int32{created.Load(), started.Load(), logged.Load(), removed.Load()}; counts != want[failAt] {
				t.Errorf("create/start/logs/remove %v, err %v", counts, err)
			}
		})
	}
}
