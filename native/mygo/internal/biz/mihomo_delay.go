package biz

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const (
	delayTestTimeoutMs   = 2000
	delayTestConcurrency = 6
)

var delayTargets = []string{secureHealthCheckURL, secureCloudflareHealthCheckURL}

type nodeDelay struct {
	provisional bool
	region      string
	ms          int
	successes   int
	targets     int
	checkedAt   int64
}

func (d nodeDelay) unstable() bool {
	return d.successes > 0 && d.targets > 1 && d.successes < d.targets
}

func (m *MihomoProcess) ConfigureDelayTest(target string, timeoutMs int) {
	if !validDelayTestTarget(target) {
		target = defaultDelayTestTarget
	}
	if !validDelayTestTimeoutMs(timeoutMs) {
		timeoutMs = defaultDelayTestTimeoutMs
	}
	m.cacheMu.Lock()
	if m.delayTarget != target || m.delayTimeoutMs != timeoutMs {
		m.delayTarget, m.delayTimeoutMs = target, timeoutMs
		m.batch, m.catalog = nil, nil
		clear(m.delayCache)
		clear(m.pendingDelays)
		m.nodeRevision++
	}
	m.cacheMu.Unlock()
}

func (m *MihomoProcess) delayTestConfig() ([]string, int) {
	m.cacheMu.Lock()
	target := m.delayTarget
	timeoutMs := m.delayTimeoutMs
	targets := m.customDelayTargets
	m.cacheMu.Unlock()
	if len(targets) == 0 {
		targets = delayTargets
	}
	if !validDelayTestTimeoutMs(timeoutMs) {
		timeoutMs = defaultDelayTestTimeoutMs
	}
	switch target {
	case "gstatic":
		if len(targets) >= 1 {
			return []string{targets[0]}, timeoutMs
		}
		return []string{secureHealthCheckURL}, timeoutMs
	case "cloudflare":
		if len(targets) >= 2 {
			return []string{targets[1]}, timeoutMs
		}
		return []string{secureCloudflareHealthCheckURL}, timeoutMs
	default:
		return slices.Clone(targets), timeoutMs
	}
}

// A batch belongs to the current subscription. Resetting it cancels both
// pending HTTP work and the queue, including requests that have not begun.
func (m *MihomoProcess) probeSession(parent context.Context) (context.Context, uint64, func()) {
	m.cacheMu.Lock()
	if m.replacing {
		m.cacheMu.Unlock()
		ctx, cancel := context.WithCancel(parent)
		cancel()
		return ctx, 0, cancel
	}
	if m.probeContext == nil {
		m.probeContext, m.cancelProbes = context.WithCancel(context.Background())
	}
	scope, generation := m.probeContext, m.generation
	m.cacheMu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(scope, cancel)
	return ctx, generation, func() { stop(); cancel() }
}

func (m *MihomoProcess) TestNodeDelay(parent context.Context, name string, timeoutMs int) (*int, error) {
	delay, _, err := m.TestNodeDelayDetail(parent, name, timeoutMs)
	return delay, err
}

func (m *MihomoProcess) TestNodeDelayDetail(parent context.Context, name string, timeoutMs int) (*int, bool, error) {
	ctx, generation, done := m.probeSession(parent)
	defer done()
	targets, configuredTimeout := m.delayTestConfig()
	if timeoutMs <= 0 {
		timeoutMs = configuredTimeout
	}
	m.cacheMu.Lock()
	valid := m.catalog == nil && !m.hasProviders || m.catalog != nil && slices.ContainsFunc(m.catalog.rows, func(node ProxyNode) bool { return node.Name == name })
	m.cacheMu.Unlock()
	if !valid || builtInProxyNames[name] || strategyTargetSet[name] || IsBlockedSelectableNodeName(name) {
		return nil, false, errors.New("节点列表已更新，请重新选择")
	}
	return m.measureDelayDetail(ctx, generation, name, timeoutMs, targets, true)
}

func (m *MihomoProcess) measureDelay(ctx context.Context, generation uint64, name string, timeoutMs int, targets []string, manual bool) (*int, error) {
	delay, _, err := m.measureDelayDetail(ctx, generation, name, timeoutMs, targets, manual)
	return delay, err
}

func (m *MihomoProcess) measureDelayDetail(ctx context.Context, generation uint64, name string, timeoutMs int, targets []string, manual bool) (*int, bool, error) {
	m.cacheMu.Lock()
	if m.generation != generation || ctx.Err() != nil {
		m.cacheMu.Unlock()
		return nil, false, context.Canceled
	}
	if active := m.pendingDelays[name]; active != nil && active.Err() == nil {
		m.cacheMu.Unlock()
		return nil, false, errDelayBusy
	}
	m.pendingDelays[name] = ctx
	provider := m.providerCache[name]
	var providerVersion uint64
	if m.catalog != nil {
		providerVersion = m.catalog.providerVersion
	}
	m.cacheMu.Unlock()

	path := proxyResource(name, provider)
	if provider != "" {
		path += "/healthcheck"
	} else {
		path += "/delay"
	}
	path += "?timeout=" + strconv.Itoa(timeoutMs)
	if manual {
		path += "&view=youyu"
		if providerVersion != 0 {
			path += "&ifProviders=" + strconv.FormatUint(providerVersion, 10)
		}
	}
	path += "&url="
	client := m.httpClient
	if need := time.Duration(timeoutMs)*time.Millisecond + 2*time.Second; need > client.Timeout {
		client = &http.Client{
			Transport:     m.httpClient.Transport,
			CheckRedirect: m.httpClient.CheckRedirect,
			Timeout:       need,
		}
	}
	results := make([]int, len(targets))
	var obsolete atomic.Bool
	var wg sync.WaitGroup
	probe := func(i int) {
		var res struct{ Delay int }
		err := m.controller(ctx, client, http.MethodGet, path+url.QueryEscape(targets[i]), nil, &res)
		if err == nil && res.Delay > 0 && res.Delay < timeoutMs {
			results[i] = res.Delay
		} else if err == controllerStatus(http.StatusConflict) || err == controllerStatus(http.StatusNotFound) {
			obsolete.Store(true)
		}
	}
	for i := range targets {
		if i == len(targets)-1 {
			probe(i)
		} else {
			wg.Go(func() { probe(i) })
		}
	}
	wg.Wait()
	sum, successes := 0, 0
	for _, delay := range results {
		if delay > 0 {
			sum += delay
			successes++
		}
	}
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.generation != generation || m.pendingDelays[name] != ctx {
		return nil, false, context.Canceled
	}
	delete(m.pendingDelays, name)
	if obsolete.Load() {
		return nil, false, context.Canceled
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	measured := nodeDelay{successes: successes, targets: len(targets), checkedAt: time.Now().UnixNano()}
	if successes != 0 {
		measured.ms = (sum + successes/2) / successes
	}
	if m.batch != nil && m.batch.ctx == ctx {
		m.batch.results[name] = measured
	} else {
		m.delayCache[name] = measured
		m.nodeRevision++
	}
	if successes == 0 {
		return nil, false, nil
	}
	return &measured.ms, measured.unstable(), nil
}

// confirmNodeDelay runs a lightweight second-target verification for an
// autoBatch candidate that passed a single initial probe.
func (m *MihomoProcess) confirmNodeDelay(ctx context.Context, generation uint64, name string, timeoutMs int, target string) (confirmed bool, err error) {
	m.cacheMu.Lock()
	if m.generation != generation || ctx.Err() != nil {
		m.cacheMu.Unlock()
		return false, context.Canceled
	}
	if active := m.pendingDelays[name]; active != nil && active.Err() == nil {
		m.cacheMu.Unlock()
		return false, errDelayBusy
	}
	prev := m.delayCache[name]
	m.pendingDelays[name] = ctx
	provider := m.providerCache[name]
	var version uint64
	if m.catalog != nil {
		version = m.catalog.providerVersion
	}
	m.cacheMu.Unlock()

	path := proxyResource(name, provider)
	if provider != "" {
		path += "/healthcheck"
	} else {
		path += "/delay"
	}
	path += "?view=youyu&timeout=" + strconv.Itoa(timeoutMs) + "&url=" + url.QueryEscape(target)
	if version != 0 {
		path += "&ifProviders=" + strconv.FormatUint(version, 10)
	}

	client := m.httpClient
	if need := time.Duration(timeoutMs)*time.Millisecond + 2*time.Second; need > client.Timeout {
		client = &http.Client{
			Transport:     m.httpClient.Transport,
			CheckRedirect: m.httpClient.CheckRedirect,
			Timeout:       need,
		}
	}
	var res struct{ Delay int }
	reqErr := m.controller(ctx, client, http.MethodGet, path, nil, &res)

	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.generation != generation || m.pendingDelays[name] != ctx {
		return false, context.Canceled
	}
	delete(m.pendingDelays, name)
	// The delay endpoint reports failed probes as 503/504. Controller errors
	// and incomplete replies are not evidence that the second target is down.
	failed := reqErr == controllerStatus(http.StatusServiceUnavailable) || reqErr == controllerStatus(http.StatusGatewayTimeout)
	expired := ctx.Err() == context.DeadlineExceeded && errors.Is(reqErr, context.DeadlineExceeded)
	measured := reqErr == nil && res.Delay > 0 && ctx.Err() == nil
	if ctx.Err() == context.Canceled || prev.ms <= 0 || prev.successes <= 0 || (!measured && !failed && !expired) {
		return false, context.Canceled
	}
	next := prev
	next.checkedAt = time.Now().UnixNano()
	next.targets = max(prev.targets+1, 2)
	if measured && res.Delay < timeoutMs {
		next.successes = prev.successes + 1
		next.provisional = false
		next.ms = (prev.ms*prev.successes + res.Delay + next.successes/2) / next.successes
		confirmed = true
	}
	m.delayCache[name] = next
	m.nodeRevision++
	return confirmed, nil
}

func proxyResource(name, provider string) string {
	if provider != "" {
		return "/providers/proxies/" + url.PathEscape(provider) + "/" + url.PathEscape(name)
	}
	return "/proxies/" + url.PathEscape(name)
}

func (m *MihomoProcess) pickBest(nodes []ProxyNode, policy NodeSelectionPolicy, fallback bool) string {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	var best, active string
	var lowest, activeCost float64
	now := time.Now()
	cutoff := now.Add(-autoDelayAge).UnixNano()
	for _, n := range nodes {
		d := m.delayCache[n.Name]
		if d.ms <= 0 || d.checkedAt < cutoff || d.checkedAt > now.UnixNano() || (d.unstable() || d.provisional) && !fallback {
			continue
		}
		cost := float64(d.ms) + policy.adjustment(n.Name, now)
		if d.successes == 1 && d.targets == 1 && m.delayTarget == "auto" {
			cost += 40
		}
		if d.unstable() {
			cost += 300
		}
		if n.Active && !d.unstable() && !d.provisional {
			active, activeCost = n.Name, cost
		}
		if best == "" || cost < lowest {
			best, lowest = n.Name, cost
		}
	}
	if active != "" && activeCost <= lowest+max(8, lowest*0.1) {
		return active
	}
	return best
}
