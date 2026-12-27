package biz

import (
	"context"
	"testing"
)

func TestSessionOwnershipAndReset(t *testing.T) {
	s := cloudTestService(t, t.TempDir(), "")
	attachMockRunningCore(t, s, newMockController(t, nil), "https://example.invalid/sub")
	begin := func(kind, target, id string) (context.Context, *OperationRequest) {
		req := &OperationRequest{RequestID: id}
		ctx, done, err := s.tests.start(t.Context(), kind, target, req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(done)
		return ctx, req
	}
	site, req := begin("sites", "", "sites")
	s.tests.save(site, req, ConnectivityResult{Key: "steam", Status: "available"})
	bw, bandReq := begin("bandwidth", "JP-01", "bw")
	s.tests.save(bw, bandReq, NodeBandwidthResult{NodeName: "JP-01", Mbps: 21})
	delay, _ := begin("delays", "", "batch")
	m := s.mihomo
	m.cacheMu.Lock()
	m.batch = &delayBatch{ctx: delay, results: map[string]nodeDelay{"JP-01": {ms: 41, successes: 1, targets: 2}}}
	m.cacheMu.Unlock()
	sites := s.testSession("sites")
	delays := s.testSession("delays")
	if len(sites.Running) != 1 || len(sites.Sites) != 1 || len(delays.Delays) != 1 || delays.Delays[0].Delay != 41 || !delays.Delays[0].Unstable {
		t.Fatal(sites, delays)
	}
	s.clearNetworkOverview()
	if after := s.testSession("sites"); after.TestEpoch != sites.TestEpoch || after.RouteEpoch == sites.RouteEpoch {
		t.Fatal("incorrect route invalidation", sites, after)
	}
	s.tests.save(site, req, ConnectivityResult{Key: "cloudflare"})
	if site.Err() == nil || len(s.testSession("sites").Sites) != 0 || bw.Err() != nil || delay.Err() != nil || s.testSession("bandwidth").Bandwidth["JP-01"].Mbps != 21 {
		t.Fatal("route change discarded node data or kept old sites")
	}
	s.bumpSubscriptionRevision()
	if after := s.testSession("bandwidth"); after.TestEpoch == sites.TestEpoch || after.RouteEpoch == sites.RouteEpoch {
		t.Fatal("incorrect source invalidation", sites, after)
	}
	if bw.Err() == nil || delay.Err() == nil || len(s.testSession("bandwidth").Bandwidth) != 0 || len(s.testSession("delays").Running) != 0 {
		t.Fatal("subscription change kept stale measurements")
	}
}
