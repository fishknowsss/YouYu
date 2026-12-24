package biz

import (
	"context"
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
}

type NodeTestProgress struct {
	RequestID string           `json:"requestId"`
	Changes   []NodeTestChange `json:"changes"`
}

func (s *Service) runNodeTests(ctx context.Context, req *OperationRequest) error {
	ctx, cancel := context.WithCancel(ctx)
	s.nodeTestMu.Lock()
	if s.nodeCancel != nil {
		(*s.nodeCancel)()
	}
	s.nodeCancel = &cancel
	s.nodeTestMu.Unlock()
	defer func() {
		cancel()
		s.nodeTestMu.Lock()
		if s.nodeCancel == &cancel {
			s.nodeCancel = nil
		}
		s.nodeTestMu.Unlock()
	}()
	var publish func([]NodeTestChange)
	if req != nil && s.opts.OnNodeTests != nil {
		publish = func(changes []NodeTestChange) {
			s.opts.OnNodeTests(ctx, NodeTestProgress{RequestID: req.RequestID, Changes: changes})
		}
	}
	return s.mihomo.testAllNodes(ctx, nil, publish)
}

func (s *Service) cancelNodeTests() {
	s.nodeTestMu.Lock()
	if s.nodeCancel != nil {
		(*s.nodeCancel)()
		s.nodeCancel = nil
	}
	s.nodeTestMu.Unlock()
}

func (m *MihomoProcess) testAllNodes(parent context.Context, nodes []ProxyNode, publish func([]NodeTestChange)) error {
	ctx, generation, done := m.probeSession(parent)
	defer done()
	if len(nodes) == 0 {
		var err error
		nodes, err = m.ListNodes(ctx)
		if err != nil {
			return err
		}
	}
	targets, timeoutMs := m.delayTestConfig()
	var events chan NodeTestChange
	if publish != nil {
		events = make(chan NodeTestChange, 2*delayTestConcurrency)
	}
	var next atomic.Uint64
	var wg sync.WaitGroup
	for range min(delayTestConcurrency, len(nodes)) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(nodes) {
					return
				}
				name := nodes[i].Name
				if events != nil {
					events <- NodeTestChange{Index: i, Name: name, TestState: "testing"}
				}
				ms, err := m.measureDelay(ctx, generation, name, timeoutMs, targets)
				if events != nil && err == nil {
					change := NodeTestChange{Index: i, Name: name, TestState: "failed"}
					if ms != nil {
						change.Delay, change.TestState = *ms, "tested"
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
	if err := ctx.Err(); err != nil {
		return err
	}
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.generation != generation {
		return context.Canceled
	}
	return nil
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
				publish(slices.Collect(maps.Values(latest)))
				clear(latest)
			}
		}
	}
}
