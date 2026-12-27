package biz

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type NodeTestChange struct {
	Index     int    `json:"index"`
	Name      string `json:"name"`
	TestState string `json:"testState"`
	Delay     int    `json:"delay,omitzero"`
	Unstable  bool   `json:"unstable,omitzero"`
}

type NodeTestProgress struct {
	RequestID string           `json:"requestId"`
	Changes   []NodeTestChange `json:"changes"`
}

var errDelayBusy = errors.New("已有节点正在测速")

type nodeTestRun struct {
	ctx    context.Context
	cancel func()
}

func (s *Service) hasNodeTestsOpsLocked() bool {
	for name, run := range s.nodeTests {
		if run.ctx.Err() != nil {
			delete(s.nodeTests, name)
		}
	}
	return len(s.nodeTests) > 0
}

func (s *Service) cancelDelayTests() {
	var cancels []func()
	s.opsMu.Lock()
	if s.autoCancel != nil {
		cancels = append(cancels, *s.autoCancel)
		s.autoCancel = nil
	}
	for _, run := range s.nodeTests {
		cancels = append(cancels, run.cancel)
	}
	clear(s.nodeTests)
	s.opsMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

// Register before releasing lifecycleMu, then never hold it across a probe.
func (s *Service) beginNodeTest(parent context.Context, name string, req *OperationRequest) (context.Context, func(), error) {
	ctx, cancel := s.withOperation(parent, req)
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if err := s.registerNodeTest(ctx, name, cancel); err != nil {
		cancel()
		return nil, nil, err
	}
	return ctx, func() {
		cancel()
		s.opsMu.Lock()
		if run := s.nodeTests[name]; run != nil && run.ctx == ctx {
			delete(s.nodeTests, name)
		}
		s.opsMu.Unlock()
	}, nil
}

func (s *Service) registerNodeTest(ctx context.Context, name string, cancel func()) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.checkMutation(); err != nil {
		return err
	}
	s.stateMu.Lock()
	sleeping := s.sleeping
	s.stateMu.Unlock()
	if sleeping || !s.isRunning() {
		return errors.New("请先连接代理")
	}
	s.opsMu.Lock()
	defer s.opsMu.Unlock()
	if s.autoCancel != nil || s.hasNodeTestsOpsLocked() && (name == "" || s.nodeTests[""] != nil || s.nodeTests[name] != nil || len(s.nodeTests) >= delayTestConcurrency) {
		return errDelayBusy
	}
	if s.nodeTests == nil {
		s.nodeTests = make(map[string]*nodeTestRun)
	}
	s.nodeTests[name] = &nodeTestRun{ctx, cancel}
	return nil
}

func (s *Service) testNode(parent context.Context, name string, req *OperationRequest) (NodeDelayResult, error) {
	ctx, done, err := s.beginNodeTest(parent, name, req)
	if err != nil {
		return NodeDelayResult{}, err
	}
	defer done()
	delay, unstable, err := s.mihomo.TestNodeDelayDetail(ctx, name, 0)
	if err != nil {
		return NodeDelayResult{}, err
	}
	result := NodeDelayResult{Name: name, TestState: "failed"}
	if delay != nil {
		result.Delay, result.Unstable, result.TestState = *delay, unstable, "tested"
	}
	s.rememberMeasurements(ctx, []NodeDelayResult{result}, nil)
	s.notifyDesktop()
	return result, ctx.Err()
}

func batchResults(results map[string]nodeDelay) []NodeDelayResult {
	out := make([]NodeDelayResult, 0, len(results))
	for name, r := range results {
		state := "tested"
		if r.ms == 0 {
			state = "failed"
		}
		out = append(out, NodeDelayResult{Name: name, Delay: r.ms, Unstable: r.unstable(), TestState: state})
	}
	return out
}

func (s *Service) runNodeTests(parent context.Context, req *OperationRequest, targets ...string) error {
	ctx, done, err := s.beginNodeTest(parent, "", req)
	if err != nil {
		return err
	}
	defer done()
	var publish func([]NodeTestChange)
	if req != nil && s.opts.OnNodeTests != nil {
		publish = func(changes []NodeTestChange) {
			s.opts.OnNodeTests(ctx, NodeTestProgress{RequestID: req.RequestID, Changes: changes})
		}
	}
	results, err := s.mihomo.measureBatch(ctx, nil, targets, publish)
	if err != nil {
		return err
	}
	s.rememberMeasurements(ctx, batchResults(results), nil)
	return ctx.Err()
}

type delayBatch struct {
	ctx      context.Context
	results  map[string]nodeDelay
	selected map[string]bool
}

func (m *MihomoProcess) testAllNodes(parent context.Context, nodes []ProxyNode, publish func([]NodeTestChange)) error {
	_, err := m.measureBatch(parent, nodes, nil, publish)
	return err
}

func (m *MihomoProcess) measureBatch(parent context.Context, nodes []ProxyNode, requested []string, publish func([]NodeTestChange)) (map[string]nodeDelay, error) {
	ctx, generation, done := m.probeSession(parent)
	defer done()
	if len(nodes) == 0 {
		var err error
		nodes, err = m.ListNodes(ctx)
		if err != nil {
			return nil, err
		}
	}
	var selected map[string]bool
	var indexes []int
	count := len(nodes)
	if len(requested) != 0 {
		selected = make(map[string]bool, len(requested))
		for _, name := range requested {
			selected[name] = true
		}
		indexes = make([]int, 0, len(requested))
		for i, node := range nodes {
			if selected[node.Name] {
				indexes = append(indexes, i)
			}
		}
		count = len(indexes)
		if count != len(requested) {
			return nil, errCatalogChanged
		}
	}
	if count == 0 {
		return nil, errors.New("没有可测速的节点")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	batch := &delayBatch{ctx: ctx, results: make(map[string]nodeDelay, count), selected: selected}
	m.cacheMu.Lock()
	if ctx.Err() != nil || generation != m.generation {
		m.cacheMu.Unlock()
		return nil, context.Canceled
	}
	if m.batch != nil && m.batch.ctx.Err() == nil {
		m.cacheMu.Unlock()
		return nil, errDelayBusy
	}
	m.batch = batch
	m.cacheMu.Unlock()
	targets, timeoutMs := m.delayTestConfig()
	var events chan NodeTestChange
	if publish != nil {
		events = make(chan NodeTestChange, 2*delayTestConcurrency)
	}
	var next atomic.Uint64
	var wg sync.WaitGroup
	for range min(delayTestConcurrency, count) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= count {
					return
				}
				if indexes != nil {
					i = indexes[i]
				}
				name := nodes[i].Name
				if events != nil {
					events <- NodeTestChange{Index: i, Name: name, TestState: "testing"}
				}
				ms, unstable, err := m.measureDelayDetail(ctx, generation, name, timeoutMs, targets, true)
				if err != nil {
					cancel()
					return
				}
				if events != nil {
					change := NodeTestChange{Index: i, Name: name, TestState: "failed"}
					if ms != nil {
						change.Delay, change.Unstable, change.TestState = *ms, unstable, "tested"
					}
					events <- change
				}
			}
		})
	}
	if events == nil {
		wg.Wait()
	} else {
		go func() { wg.Wait(); close(events) }()
		publishNodeTests(ctx, events, publish)
	}
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.batch != batch {
		return nil, context.Canceled
	}
	m.batch = nil
	if ctx.Err() != nil || m.generation != generation {
		return nil, context.Canceled
	}
	maps.Copy(m.delayCache, batch.results)
	m.nodeRevision++
	return batch.results, nil
}

// Match the Windows progress cadence without re-reading the controller.
// The caller gets a final snapshot, so fast batches need no intermediate IPC.
func publishNodeTests(ctx context.Context, events <-chan NodeTestChange, publish func([]NodeTestChange)) {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	latest := make(map[int]NodeTestChange)
	for {
		select {
		case change, ok := <-events:
			if !ok {
				return
			}
			latest[change.Index] = change
		case <-ticker.C:
			if len(latest) > 0 && ctx.Err() == nil {
				changes := slices.Collect(maps.Values(latest))
				slices.SortFunc(changes, func(a, b NodeTestChange) int { return a.Index - b.Index })
				publish(changes)
				clear(latest)
			}
		}
	}
}
