package biz

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"
)

const bandwidthTestDefaultSec = 4

// A balancing group has no fixed current node. Pass the group itself and
// let the core resolve the actual connection to the download target.
func (m *MihomoProcess) bandwidthRoute(ctx context.Context, name string) (string, error) {
	m.cacheMu.Lock()
	catalog, hasProviders := m.catalog, m.hasProviders
	m.cacheMu.Unlock()
	if name != "" {
		if hasProviders && catalog == nil {
			if _, err := m.ListNodes(ctx); err != nil {
				return "", err
			}
		}
		m.cacheMu.Lock()
		provider := m.providerCache[name]
		m.cacheMu.Unlock()
		return proxyResource(name, provider), nil
	}
	m.mu.Lock()
	mode := m.liveMode
	m.mu.Unlock()
	switch mode {
	case "direct":
		return "/proxies/DIRECT", nil
	case "global":
		return "/proxies/GLOBAL", nil
	}
	if catalog != nil && catalog.root != "" {
		return proxyResource(catalog.root, ""), nil
	}
	live, err := m.readDesktopCatalog(ctx, "&state=1", false)
	if err != nil {
		return "", err
	}
	if _, ok := live.Groups[SelectorName]; ok {
		return proxyResource(SelectorName, ""), nil
	}
	for _, candidate := range effectiveCurrentGroups {
		if _, ok := live.Groups[candidate]; ok {
			return proxyResource(candidate, ""), nil
		}
	}
	return "", errors.New("当前线路不可用")
}

func (m *MihomoProcess) TestNodeBandwidth(ctx context.Context, name string, seconds int) NodeBandwidthResult {
	result := NodeBandwidthResult{NodeName: name}
	if !m.IsRunning() {
		result.Error = "先启动代理"
		return result
	}
	if seconds < 3 || seconds > 5 {
		seconds = bandwidthTestDefaultSec
	}
	m.cacheMu.Lock()
	if m.replacing != nil {
		m.cacheMu.Unlock()
		result.Error = "正在更新订阅"
		return result
	}
	if m.cancelDownload != nil {
		m.cacheMu.Unlock()
		result.Error = "已有节点在测速"
		return result
	}
	ctx, cancel := context.WithCancel(ctx)
	m.cancelDownload = cancel
	generation := m.generation
	m.cacheMu.Unlock()
	defer cancel()

	var sample struct {
		NodeName                    string
		Bytes, SampleBytes, SetupMs int64
		DurationMs                  float64
	}
	path, err := m.bandwidthRoute(ctx, name)
	if err == nil {
		client := &http.Client{Transport: m.httpClient.Transport, CheckRedirect: m.httpClient.CheckRedirect, Timeout: time.Duration(seconds+1) * time.Second}
		err = m.controller(ctx, client, http.MethodPost, fmt.Sprintf("%s/bandwidth?seconds=%d", path, seconds), nil, &sample)
	}
	m.cacheMu.Lock()
	current := generation == m.generation
	if current {
		m.cancelDownload = nil
	}
	m.cacheMu.Unlock()
	switch {
	case !current || ctx.Err() != nil:
		result.Error = "测速已取消"
	case errors.Is(err, controllerStatus(http.StatusConflict)):
		result.Error = "已有节点在测速"
	case err != nil || sample.NodeName == "" || sample.Bytes > 10_000_000 ||
		sample.SampleBytes <= 0 || sample.SampleBytes >= sample.Bytes || sample.DurationMs <= 0:
		result.Error = "无法测得下载速度"
	default:
		result.NodeName = sample.NodeName
		result.Bytes = sample.Bytes
		result.SampleBytes = sample.SampleBytes
		result.SetupMs = sample.SetupMs
		result.DurationMs = max(1, int64(math.Round(sample.DurationMs)))
		result.ShortSample = sample.DurationMs < 500 || sample.SampleBytes < 64<<10
		result.BytesPerSecond = float64(sample.SampleBytes) * 1000 / sample.DurationMs
		result.Mbps = result.BytesPerSecond / 125_000
	}
	return result
}
