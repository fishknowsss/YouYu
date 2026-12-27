package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type controllerStatus int

func (s controllerStatus) Error() string { return fmt.Sprintf("mihomo api failed: %d", s) }

var (
	controllerBuffers        = sync.Pool{New: func() any { return new(bytes.Buffer) }}
	errGroupCloseUnsupported = errors.New("controller does not support group connection close")
)

func (m *MihomoProcess) ctrlRequest(ctx context.Context, method, path string, body any, out any) error {
	return m.controller(ctx, m.httpClient, method, path, body, out)
}

func (m *MihomoProcess) controller(ctx context.Context, client *http.Client, method, path string, body any, out any) error {
	m.mu.Lock()
	port, secret := m.ports.ControllerPort, m.secret
	m.mu.Unlock()
	if port <= 0 {
		return errors.New("代理内核未运行")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return controllerStatus(resp.StatusCode)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil
	}
	limit := int64(8 << 20)
	if path == "/connections/desktop" || strings.HasPrefix(path, "/connections/desktop?cursor=") {
		// The compact endpoint declares exact row counts. Only a real large
		// table earns additional space, and decoding verifies that declaration.
		if rows, err := strconv.ParseInt(resp.Header.Get("YouYu-Connection-Rows"), 10, 32); err == nil && rows > 0 {
			limit = max(limit, min(int64(64<<20), rows*2048))
		}
	}
	if resp.ContentLength > limit {
		return errors.New("内核响应过大")
	}
	data := controllerBuffers.Get().(*bytes.Buffer)
	if resp.ContentLength > 0 {
		data.Grow(int(resp.ContentLength) + bytes.MinRead)
	}
	_, err = data.ReadFrom(io.LimitReader(resp.Body, limit+1))
	if err == nil {
		if int64(data.Len()) > limit {
			err = errors.New("内核响应过大")
		} else if decode, ok := out.(func([]byte, http.Header) error); ok {
			err = decode(data.Bytes(), resp.Header)
		} else {
			err = json.Unmarshal(data.Bytes(), out)
		}
	}
	if data.Cap() <= 512<<10 {
		clear(data.Bytes())
		data.Reset()
		controllerBuffers.Put(data)
	}
	return err
}

type controllerStats struct {
	generation uint64
	RuntimeStats
	routeOrder  uint64
	FailedLeaf  string                `json:"failedLeaf"`
	Dials       map[string]dialTotals `json:"dials"`
	Rates       []RateSample          `json:"rates"`
	Release     *releaseTransfer      `json:"release"`
	FailedGroup string                `json:"failedGroup"`
	FailedAt    int64                 `json:"failedAt"`
	FailedCount int                   `json:"failedCount"`
	FailedTotal int                   `json:"failedTotal"`
	FailedBurst bool                  `json:"failedBurst"`
	Selected    map[string]string     `json:"selected"`
}

func (m *MihomoProcess) readStats(ctx context.Context, sample bool) (controllerStats, error) {
	if sample {
		return m.readSummary(ctx, "?sample=1")
	}
	return m.readSummary(ctx, "")
}

func (m *MihomoProcess) readSummary(ctx context.Context, query string) (controllerStats, error) {
	var result controllerStats
	if query == "?sample=1" || query == "?sample=final" {
		m.cacheMu.Lock()
		result.generation = m.generation
		m.cacheMu.Unlock()
	}
	result.UploadTotal, result.DownloadTotal = -1, -1
	started := time.Now()
	if err := m.ctrlRequest(ctx, http.MethodGet, "/connections/summary"+query, nil, &result); err != nil {
		return controllerStats{}, err
	}
	if !result.finishRead(started) {
		return controllerStats{}, errors.New("内核流量计数缺失")
	}
	return result, nil
}

func (rt *RuntimeStats) finishRead(started time.Time) bool {
	if rt.UploadTotal < 0 || rt.DownloadTotal < 0 {
		return false
	}
	// Older summaries have no clock. A wall clock correction during the
	// round trip must not move the accounting baseline into the future.
	finished := time.Now()
	if rt.SampledAt < started.UnixMilli() || rt.SampledAt > finished.UnixMilli() {
		rt.SampledAt = started.Add(finished.Sub(started) / 2).UnixMilli()
	}
	return true
}

type probeRoute struct {
	Rule, RulePayload string
	Chains            []string
}

// Read the route before sending the first HTTPS request. Even a fast 204
// can close the tunnel by the time we've returned from client.Do. The
// controller round trip must not inflate the displayed network timings.
func (m *MihomoProcess) probeRoute(ctx context.Context, port int) probeRoute {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var info probeRoute
	if err := m.ctrlRequest(ctx, http.MethodGet, fmt.Sprintf("/connections/route?port=%d", port), nil, &info); err != nil {
		return probeRoute{}
	}
	return info
}

func (m *MihomoProcess) SetMode(ctx context.Context, mode string) error {
	if mode != "rule" && mode != "global" && mode != "direct" {
		return errors.New("无效的代理模式")
	}
	m.mu.Lock()
	changed := mode != m.liveMode
	m.mu.Unlock()
	if changed && m.beforeModeChange != nil {
		m.beforeModeChange(ctx)
	}
	if err := m.ctrlRequest(ctx, http.MethodPatch, "/configs", map[string]string{"mode": mode}, nil); err != nil {
		return err
	}
	m.mu.Lock()
	m.liveMode = mode
	m.mu.Unlock()
	return nil
}

func (m *MihomoProcess) SetLogLevel(ctx context.Context, level string) error {
	norm := normalizeKernelLogLevel(level)
	if !m.IsRunning() {
		return nil
	}
	return m.ctrlRequest(ctx, http.MethodPatch, "/configs", map[string]string{"log-level": norm}, nil)
}

func (m *MihomoProcess) CloseConnection(ctx context.Context, id string) error {
	return m.ctrlRequest(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, nil)
}

func (m *MihomoProcess) CloseConnections(ctx context.Context) error {
	return m.ctrlRequest(ctx, http.MethodDelete, "/connections", nil, nil)
}

func (m *MihomoProcess) ReadConnections(ctx context.Context) (ConnectionsSnapshot, error) {
	return m.readConnections(ctx, false)
}

func (m *MihomoProcess) readConnections(ctx context.Context, preview bool) (ConnectionsSnapshot, error) {
	return m.connectionFrame(ctx, preview, "")
}
func (m *MihomoProcess) connectionFrame(ctx context.Context, preview bool, cursor string) (ConnectionsSnapshot, error) {
	empty := ConnectionsSnapshot{Connections: []ActiveConnection{}}
	if !m.IsRunning() {
		return empty, nil
	}
	path := "/connections/desktop"
	if preview {
		path = "/connections/preview"
	} else if cursor != "" {
		path += "?cursor=" + url.QueryEscape(cursor)
	}
	result := ConnectionsSnapshot{TotalCount: -1}
	decode := func(data []byte, header http.Header) error {
		rows, _ := strconv.Atoi(header.Get("YouYu-Connection-Rows"))
		if rows > 0 && cursor == "" {
			capacity := min(rows, 16_384)
			if preview {
				capacity = min(capacity, 24)
			}
			result.Connections = make([]ActiveConnection, 0, capacity)
		}
		if err := json.Unmarshal(data, &result); err != nil {
			return err
		}
		count := result.TotalCount
		if preview {
			count = min(count, 24)
		}
		if result.BasedOn != cursor && result.BasedOn != "" || (len(result.Counters) > 0 && result.BasedOn == "") {
			return errors.New("连接增量已失效")
		}
		if result.Connections == nil || len(result.Connections)+len(result.Counters) != count || (rows > 0 && rows != count) {
			return errors.New("内核连接列表不完整")
		}
		return nil
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, path, nil, decode); err != nil {
		return empty, err
	}
	return result, nil
}

func isDirectOrBuiltInChain(chains []string) bool {
	if len(chains) == 0 {
		return true
	}
	for _, item := range chains {
		upper := strings.ToUpper(strings.TrimSpace(item))
		if upper == "DIRECT" || builtInProxyNames[upper] {
			return true
		}
	}
	return false
}

func normalizeCloseTargets(targets []string) []string {
	seen := make(map[string]bool, len(targets))
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		trimmed := strings.TrimSpace(t)
		if trimmed == "" || strings.EqualFold(trimmed, "DIRECT") || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}

func (m *MihomoProcess) CloseGroupConnections(ctx context.Context, targets ...string) error {
	if !m.IsRunning() {
		return nil
	}
	cleanTargets := normalizeCloseTargets(targets)
	if len(cleanTargets) == 0 {
		return m.closeGroupConnectionsLegacy(ctx, nil)
	}
	var qs strings.Builder
	for i, target := range cleanTargets {
		if i > 0 {
			qs.WriteByte('&')
		}
		qs.WriteString("group=")
		qs.WriteString(url.QueryEscape(target))
	}
	var resp struct {
		Closed *int `json:"closed"`
	}
	decode := func(data []byte, _ http.Header) error {
		if len(bytes.TrimSpace(data)) == 0 {
			return errGroupCloseUnsupported
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			return err
		}
		if resp.Closed == nil {
			return errGroupCloseUnsupported
		}
		return nil
	}
	err := m.ctrlRequest(ctx, http.MethodDelete, "/connections/group?"+qs.String(), nil, decode)
	if err == nil {
		return nil
	}
	// Fall back to legacy per-ID deletion on unpatched cores (204 from /{id}
	// or 404/405 from older test stubs).
	if errors.Is(err, controllerStatus(http.StatusNotFound)) ||
		errors.Is(err, controllerStatus(http.StatusMethodNotAllowed)) ||
		errors.Is(err, errGroupCloseUnsupported) {
		return m.closeGroupConnectionsLegacy(ctx, cleanTargets)
	}
	return err
}

func (m *MihomoProcess) closeGroupConnectionsLegacy(ctx context.Context, targets []string) error {
	snap, err := m.ReadConnections(ctx)
	if err != nil {
		return err
	}
	targetSet := make(map[string]bool, len(targets))
	for _, t := range targets {
		targetSet[t] = true
	}
	var closeErr error
	for _, conn := range snap.Connections {
		if conn.ID == "" || isDirectOrBuiltInChain(conn.Chains) {
			continue
		}
		matched := len(targetSet) == 0
		if !matched {
			for _, item := range conn.Chains {
				if targetSet[item] {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		if err := m.CloseConnection(ctx, conn.ID); err != nil && !errors.Is(err, controllerStatus(http.StatusNotFound)) {
			closeErr = errors.Join(closeErr, err)
		}
	}
	return closeErr
}

func (m *MihomoProcess) FlushDNSCache(ctx context.Context) error {
	return m.ctrlRequest(ctx, http.MethodPost, "/cache/dns/flush", nil, nil)
}

func (m *MihomoProcess) UpdateProviders(ctx context.Context) error {
	var resp struct{ Names []string }
	if err := m.ctrlRequest(ctx, http.MethodGet, "/providers/proxies?view=youyu-http", nil, &resp); err != nil {
		return err
	}
	update := func(name string) error {
		return m.ctrlRequest(ctx, http.MethodPut, "/providers/proxies/"+url.PathEscape(name), nil, nil)
	}
	if len(resp.Names) == 0 {
		return nil
	}
	if len(resp.Names) == 1 {
		return update(resp.Names[0])
	}

	// Each HTTP provider owns a distinct scoped cache. Limit downloads and
	// parse buffers, and drain started PUTs on failure before releasing lifecycleMu.
	queue, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var next atomic.Uint64
	var wg sync.WaitGroup
	for range min(3, len(resp.Names)) {
		wg.Go(func() {
			for queue.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(resp.Names) {
					return
				}
				if err := update(resp.Names[i]); err != nil {
					stop(err)
					return
				}
			}
		})
	}
	wg.Wait()
	return context.Cause(queue)
}
