package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/fishknowsss/YouYu/experiments/mygo-smoke/kernel"
)

const coreFixture = `proxies:
  - { name: Loopback A, type: direct }
  - { name: Loopback B, type: direct }
proxy-groups:
  - { name: 节点选择, type: select, proxies: [Loopback A, Loopback B] }
rules:
  - MATCH,节点选择
`

// One focused real-child acceptance pass; it sends traffic only to its own
// loopback HTTP fixture, without changing the machine's proxy configuration.
func checkCore() (resultErr error) {
	dir, err := os.MkdirTemp(".cache", "core-acceptance-")
	if err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	subscription := filepath.Join(dir, "local.yaml")
	if err := os.WriteFile(subscription, []byte(coreFixture), 0600); err != nil {
		return err
	}
	options, err := developmentCoreOptions(filepath.Join(dir, "work"))
	if err != nil {
		return err
	}
	r, err := kernel.New(options)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, r.Close()) }()
	if _, err := r.SaveSettings(kernel.Settings{SubscriptionPath: subscription, Mode: "rule"}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	snapshot, err := r.Start(ctx)
	if err != nil {
		return err
	}
	if snapshot.Status != "running" || snapshot.MixedPort == snapshot.ControllerPort || len(snapshot.Nodes) < 2 {
		return errors.New("invalid running core snapshot")
	}
	proxyPort, controllerPort := snapshot.MixedPort, snapshot.ControllerPort
	unauthorized, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/version", controllerPort))
	if err != nil {
		return err
	}
	unauthorized.Body.Close()
	if unauthorized.StatusCode != http.StatusUnauthorized {
		return errors.New("core controller accepted unauthenticated request")
	}
	if _, err := r.SelectNode(ctx, "missing node"); err == nil {
		return errors.New("core accepted unknown node")
	}
	snapshot, err = r.SelectNode(ctx, "Loopback B")
	if err != nil {
		return err
	}
	if snapshot.CurrentNode != "Loopback B" {
		return errors.New("real node selection did not change")
	}
	if _, err := r.SetMode(ctx, "direct"); err != nil {
		return err
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "youyu-core-loopback-ok") }))
	defer server.Close()
	proxy, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", proxyPort))
	transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	response, err := client.Get(server.URL)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 128))
	response.Body.Close()
	if err != nil || string(data) != "youyu-core-loopback-ok" {
		return errors.New("traffic did not pass through real mixed proxy listener")
	}
	if _, err := r.Stop(); err != nil {
		return err
	}
	for _, port := range []int{proxyPort, controllerPort} {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 250*time.Millisecond)
		if err == nil {
			conn.Close()
			return fmt.Errorf("owned core port %d still listening after stop", port)
		}
	}
	// Reload only persisted development settings; the old user profile is untouched.
	reloaded, err := kernel.New(options)
	if err != nil {
		return err
	}
	defer reloaded.Close()
	if reloaded.Snapshot().Settings.Mode != "direct" || reloaded.Snapshot().Settings.SubscriptionPath != subscription {
		return errors.New("development settings did not persist")
	}
	if err := r.Close(); err != nil {
		return err
	}
	if _, err := r.Start(ctx); err == nil {
		return errors.New("closed core restarted")
	}
	report := map[string]any{"passed": true, "version": snapshot.Version, "settingsPersisted": true, "controllerRequiresAuth": true, "selectedNode": snapshot.CurrentNode, "loopbackTrafficThroughProxy": true, "ownedPortsClosed": true, "closedRuntimeRejectsStart": true, "systemProxyChanged": false, "tunEnabled": false}
	output, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(".cache/core-result.json", append(output, '\n'), 0600); err != nil {
		return err
	}
	fmt.Println("Real Mihomo acceptance passed; settings, controller auth, node selection, loopback proxy traffic and stop checked once.")
	return nil
}
