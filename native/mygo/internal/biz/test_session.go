package biz

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"
)

type trackedTest struct {
	TestTask
	kind   string
	ctx    context.Context
	cancel context.CancelFunc
}

// The desktop process outlives its WebView. Keep only this connection's
// results in memory. Delay results already live in the core's node cache.
type sessionTests struct {
	mu                    sync.Mutex
	testEpoch, routeEpoch uint64
	active                map[string]*trackedTest
	sites                 map[string]ConnectivityResult
	bandwidth             map[string]NodeBandwidthResult
	manualNode            string
}

func (t *sessionTests) cancel(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if task := t.active[id]; task != nil {
		task.cancel()
		delete(t.active, id)
	}
}

func (t *sessionTests) snapshot() (testEpoch, routeEpoch uint64, batchID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, task := range t.active {
		if task.kind == "delays" && task.Target == "" && task.ctx.Err() == nil {
			batchID = id
			break
		}
	}
	return t.testEpoch, t.routeEpoch, batchID
}

// The active manual node can differ from the saved preference after a refresh.
func (t *sessionTests) setManualNode(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.manualNode != name {
		t.manualNode = name
		t.resetLocked(false)
	}
}

func (t *sessionTests) reset(all bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.resetLocked(all)
}

func (t *sessionTests) resetLocked(all bool) {
	for id, task := range t.active {
		if all || task.kind == "sites" || task.kind == "bandwidth" && task.Target == "" {
			task.cancel()
			delete(t.active, id)
		}
	}
	t.sites = nil
	t.routeEpoch++
	if all {
		t.testEpoch++
		t.manualNode = ""
		t.bandwidth = nil
	} else {
		delete(t.bandwidth, "")
	}
}

func (t *sessionTests) start(parent context.Context, kind, target string, req *OperationRequest, targets ...string) (context.Context, func(), error) {
	if req == nil {
		return parent, func() {}, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, task := range t.active {
		if task.ctx.Err() != nil {
			continue
		}
		if task.RequestID == req.RequestID || task.kind == kind && (target == "" || task.Target == "" || task.Target == target || kind == "bandwidth") {
			if kind == "delays" {
				return nil, nil, errDelayBusy
			}
			return nil, nil, errors.New("已有测试正在进行")
		}
	}
	if t.active == nil {
		t.active = make(map[string]*trackedTest)
	}
	if kind == "sites" {
		if target == "" {
			t.sites = nil
		} else {
			delete(t.sites, target)
		}
	}
	timeout := 2 * time.Minute
	if kind == "delays" {
		timeout = 10 * time.Minute
		if target != "" {
			timeout = 10 * time.Second
		}
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	run := &trackedTest{TestTask: TestTask{Targets: targets, RequestID: req.RequestID, Target: target, StartedAt: time.Now().UnixMilli()}, kind: kind, ctx: ctx, cancel: cancel}
	t.active[req.RequestID] = run
	return ctx, func() {
		cancel()
		t.mu.Lock()
		if t.active[req.RequestID] == run {
			delete(t.active, req.RequestID)
		}
		t.mu.Unlock()
	}, nil
}

func (t *sessionTests) save(ctx context.Context, req *OperationRequest, result any) {
	if req == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	task := t.active[req.RequestID]
	if task == nil || ctx.Err() != nil || task.ctx.Err() != nil {
		return
	}
	switch r := result.(type) {
	case ConnectivityResult:
		if t.sites == nil {
			t.sites = make(map[string]ConnectivityResult)
		}
		t.sites[r.Key] = r
	case NodeBandwidthResult:
		if r.Error == "测速已取消" {
			return
		}
		if t.bandwidth == nil {
			t.bandwidth = make(map[string]NodeBandwidthResult)
		}
		if task.Target == "" {
			t.bandwidth[""] = r
		} else if r.NodeName != "" && (t.bandwidth[""].NodeName == r.NodeName || t.manualNode == r.NodeName) {
			delete(t.bandwidth, "")
		}
		if r.NodeName != "" && r.NodeName != "DIRECT" && (task.Target != "" || r.Error == "") {
			t.bandwidth[r.NodeName] = r
		}
	}
}

func (s *Service) testSession(kind string) TestSession {
	var out TestSession
	running := s.isRunning()
	t := &s.tests
	var batch context.Context
	t.mu.Lock()
	out.TestEpoch, out.RouteEpoch = t.testEpoch, t.routeEpoch
	if !running {
		t.mu.Unlock()
		return out
	}
	for _, task := range t.active {
		if task.kind == kind && task.ctx.Err() == nil {
			out.Running = append(out.Running, task.TestTask)
			if kind == "delays" && task.Target == "" {
				batch = task.ctx
			}
		}
	}
	switch kind {
	case "sites":
		for _, result := range t.sites {
			out.Sites = append(out.Sites, result)
		}
	case "bandwidth":
		out.Bandwidth = maps.Clone(t.bandwidth)
	}
	t.mu.Unlock()
	if batch != nil {
		m := s.mihomo
		m.cacheMu.Lock()
		if batch.Err() == nil && m.batch != nil && m.batch.ctx.Err() == nil {
			out.Delays = batchResults(m.batch.results)
		}
		m.cacheMu.Unlock()
	}
	return out
}
