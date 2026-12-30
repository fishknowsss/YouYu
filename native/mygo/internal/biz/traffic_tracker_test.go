package biz

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestTrafficSlowFinalSample(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/connections/summary" || r.URL.Query().Get("sample") != "final" {
			t.Errorf("unexpected shutdown request %s", r.URL)
			w.WriteHeader(400)
			return
		}
		requests.Add(1)
		select {
		case <-r.Context().Done():
			return
		case <-time.After(1100 * time.Millisecond):
		}
		fmt.Fprintf(w, `{"uploadTotal":71,"downloadTotal":90,"selected":{%q:"Local"}}`, SelectorName)
	}))
	defer ctrl.Close()
	svc := isolatedService(t, t.TempDir())
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	svc.tracker.Start()
	snap := callSnapshot(t, svc, "stop", "[]")
	if requests.Load() != 1 || snap.Traffic.TotalUpload != 71 || snap.Traffic.TotalDownload != 90 || snap.Traffic.NodeUsage.MostUsed == nil || snap.Traffic.NodeUsage.MostUsed.Name != "Local" {
		t.Fatal("shutdown discarded a slow valid response", requests.Load(), snap.Traffic)
	}
}

func TestTrafficLastReadingOnStop(t *testing.T) {
	for _, mode := range []string{"incomplete", "crash", "outdated"} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int32
			ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/connections/summary" {
					t.Errorf("unexpected controller request %s", r.URL)
					w.WriteHeader(400)
					return
				}
				if requests.Add(1) == 1 {
					fmt.Fprint(w, `{"uploadTotal":17,"downloadTotal":26}`)
					return
				}
				fmt.Fprint(w, `{"uploadTotal":92}`)
			}))
			defer ctrl.Close()
			dir := t.TempDir()
			svc := isolatedService(t, dir)
			attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
			svc.tracker.Start()
			if _, err := svc.Execute(t.Context(), "getThroughput", nil); err != nil {
				t.Fatal(err)
			}
			wantUp, wantDown := int64(17), int64(26)
			switch mode {
			case "crash":
				svc.mihomo.mu.Lock()
				svc.mihomo.cmd = nil
				svc.mihomo.mu.Unlock()
			case "outdated":
				// A later successful sample may include an independent counter reset.
				svc.tracker.flushMu.Lock()
				svc.tracker.addSample(0, RuntimeStats{UploadTotal: 9, DownloadTotal: 15}, "next", time.Now())
				svc.tracker.flushMu.Unlock()
				wantUp, wantDown = 9, 15
			}
			got := callSnapshot(t, svc, "stop", "[]")
			if mode != "crash" && (requests.Load() != 3 || got.Diagnostics.LastError == "") {
				t.Fatal("missing retry or warning", requests.Load(), got.Diagnostics.LastError)
			}
			callSnapshot(t, svc, "stop", "[]")
			local := localLedger(dir)
			if err := local.loadLocal(); err != nil || local.cached.TotalUpload != wantUp || local.cached.TotalDownload != wantDown {
				t.Fatal("latest valid counters lost or applied twice", local.cached, err)
			}
		})
	}
}

func TestUsageControllerClock(t *testing.T) {
	t.Parallel()
	var samples atomic.Int32
	var at atomic.Int64
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/connections/summary?sample=rates" {
			t.Errorf("unexpected throughput request %s", r.URL)
		}
		stamp := time.Now().UnixMilli()
		at.Store(stamp)
		const totals = `"uploadTotal":100,"downloadTotal":500`
		switch samples.Add(1) {
		case 1:
			// The controller read the counters before the response stalled.
			time.Sleep(120 * time.Millisecond)
			fmt.Fprintf(w, `{%s,"sampledAt":%d,"rates":[{"at":%d,"down":32,"up":1}]}`, totals, stamp, stamp-500)
		case 2:
			fmt.Fprintf(w, `{%s}`, totals)
		default:
			t.Error("unexpected sample")
		}
	}))
	defer ctrl.Close()
	svc := isolatedService(t, t.TempDir())
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	svc.tracker.Start()
	defer svc.tracker.Stop()
	read := func() int64 {
		t.Helper()
		out, err := svc.Execute(t.Context(), "getThroughput", nil)
		if err != nil {
			t.Fatal(err)
		}
		rates := out.([]RateSample)
		var want []RateSample
		if samples.Load() == 1 {
			want = []RateSample{{At: at.Load() - 500, Down: 32, Up: 1}}
		}
		if rates == nil || !slices.Equal(rates, want) {
			t.Fatal("history and accounting counters must stay separate", rates)
		}
		svc.tracker.stateMu.Lock()
		defer svc.tracker.stateMu.Unlock()
		return svc.tracker.observed.SampledAt
	}
	if first := read(); first != at.Load() {
		t.Fatal("throughput timestamp was replaced on delivery", first, at.Load())
	}
	started := time.Now().UnixMilli()
	if second := read(); second < started || second > time.Now().UnixMilli() {
		t.Fatal("missing clock fallback", second)
	}
}

func TestModeTrafficAttribution(t *testing.T) {
	t.Parallel()
	var count atomic.Int32
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PATCH" && r.URL.Path == "/configs" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/proxies" {
			fmt.Fprint(w, `{"groups":{"GLOBAL":{"now":"Other"}},"runtime":{"uploadTotal":8}}`)
			return
		}
		if r.URL.Path != "/connections/summary" {
			t.Errorf("unexpected extra read %s", r.URL)
			http.Error(w, "unexpected", 400)
			return
		}
		step := count.Add(1)
		node := "Selected"
		switch step {
		case 1, 2, 4, 6:
			if r.URL.Query().Get("sample") != "final" {
				t.Error("mode change requested a full sample")
			}
		case 3:
			node = "Balance"
		case 5:
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
				t.Error("mode switch waited for the full controller timeout")
			}
			return
		}
		fmt.Fprintf(w, `{"uploadTotal":%d,"downloadTotal":%d,"selected":{%q:%q,"Balance":"","GLOBAL":"Other"}}`, step, step*100, SelectorName, node)
	}))
	defer ctrl.Close()
	svc := isolatedService(t, t.TempDir())
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	svc.tracker.Start()
	defer svc.tracker.Stop()
	mode := func(value string) {
		t.Helper()
		if err := svc.mihomo.SetMode(t.Context(), value); err != nil {
			t.Fatal(err)
		}
	}
	mode("direct") // settle Selected
	mode("rule")   // no leaf owns this interval
	if err := svc.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	mode("global") // settle Selected
	mode("rule")   // lost boundary; keep the delta unassigned
	mode("direct")
	mode("global")
	if err := svc.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	// A partial snapshot before selection cannot reset the missing counter.
	if _, err := svc.mihomo.selectedGroups(t.Context(), nil, svc.tracker.beforeNodeChange("A")); err != nil {
		t.Fatal(err)
	}
	if err := svc.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	svc.traffic.mu.Lock()
	defer svc.traffic.mu.Unlock()
	f := svc.traffic.cached
	if count.Load() != 9 || f.TotalUpload != 9 || f.TotalDownload != 900 ||
		len(f.NodeUsage) != 2 || f.NodeUsage["Selected"].Download != 200 || f.NodeUsage["Other"].Download != 100 {
		t.Fatal("unrelated or ambiguous bytes were attributed to a node", count.Load(), f.TotalDownload, f.NodeUsage)
	}
}

func TestTrafficObservationOrderAcrossResetAndRestart(t *testing.T) {
	var total int64
	core := NewMihomoProcess("", t.TempDir(), nil, nil, nil)
	tracker := NewTrafficTracker(func(up, _ int64, _ string, _ int64, _ time.Time) { total += up }, core)
	tracker.Start()
	old := core.usageSequence.Add(1)
	tracker.Stop()
	tracker.Start()
	defer tracker.Stop()
	tracker.observeUsage(old, RuntimeStats{UploadTotal: 99}, "")
	tracker.finalSample()
	if total != 0 {
		t.Fatal("reused old session", total)
	}
	first := core.usageSequence.Add(1)
	next := core.usageSequence.Add(1)
	tracker.observeUsage(next, RuntimeStats{UploadTotal: 17}, "")
	tracker.observeUsage(first, RuntimeStats{UploadTotal: 12}, "")
	tracker.observedAt = tracker.lastSampleAt
	tracker.finalSample()
	if total != 17 {
		t.Fatal("same tick or out of order", total)
	}
	stale := core.usageSequence.Add(1)
	tracker.flushMu.Lock()
	tracker.addSample(0, RuntimeStats{UploadTotal: 2}, "", tracker.lastSampleAt)
	tracker.flushMu.Unlock()
	tracker.observeUsage(stale, RuntimeStats{UploadTotal: 25}, "")
	tracker.finalSample()
	if total != 19 {
		t.Fatal("reused stale counters after reset", total)
	}
}

func TestLiveRatesDoNotSampleOrRecordUsage(t *testing.T) {
	t.Parallel()
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/connections/summary" {
			t.Errorf("unexpected display request %s", r.URL)
		}
		fmt.Fprint(w, `{"uploadTotal":170,"downloadTotal":260}`)
	}))
	defer ctrl.Close()
	svc := isolatedService(t, t.TempDir())
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	rates := svc.LiveRates(ctx)
	if first := <-rates; first.SampledAt <= 0 || first.UploadPerSecond != 0 || first.DownloadPerSecond != 0 {
		t.Fatalf("bad baseline %+v", first)
	}
	cancel()
	select {
	case _, ok := <-rates:
		if ok {
			t.Fatal("menu rates still active after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("menu rate worker did not stop")
	}
	if up, down := svc.TodayUsage(); up != 0 || down != 0 {
		t.Fatalf("display modified usage %d/%d", up, down)
	}
}

func TestLiveRateBoundaries(t *testing.T) {
	initial := RuntimeStats{UploadTotal: 700, DownloadTotal: 240, SampledAt: 1000}
	next := RuntimeStats{UploadTotal: 800, DownloadTotal: 640, SampledAt: 3000}
	if r := transferRates(initial, next); r.UploadPerSecond != 50 || r.DownloadPerSecond != 200 {
		t.Fatalf("bad delta: %+v", r)
	}
	for _, before := range []RuntimeStats{{}, {SampledAt: 3100}, {SampledAt: 1000, DownloadTotal: 700}, {SampledAt: 1000, UploadTotal: 900}} {
		if r := transferRates(before, next); r.UploadPerSecond != 0 || r.DownloadPerSecond != 0 {
			t.Fatalf("stale rate %+v", r)
		}
	}
}

func TestTrafficSwitchOvertakesSlowSample(t *testing.T) {
	t.Parallel()
	reading, reply := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(reading)
		<-reply
		fmt.Fprint(w, `{"uploadTotal":8,"downloadTotal":23}`)
	}))
	defer server.Close()
	s := isolatedService(t, t.TempDir())
	attachMockRunningCore(t, s, server, "https://sub.invalid")
	tracker := s.tracker
	tracker.Start()
	defer tracker.Stop()
	done := make(chan error, 1)
	go func() { done <- tracker.Flush(t.Context()) }()
	select {
	case <-reading:
	case err := <-done:
		t.Fatal("no request", err)
	}
	boundary := make(chan struct{})
	go func() {
		tracker.beforeNodeChange("new")(s.mihomo.usageSequence.Add(1),
			map[string]mihomoProxyItem{SelectorName: {Now: "old"}},
			&RuntimeStats{UploadTotal: 17, DownloadTotal: 42})
		close(boundary)
	}()
	select {
	case <-boundary:
	case <-time.After(time.Second):
		t.Error("selector waited for an older HTTP response")
	}
	close(reply)
	<-boundary
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	total, _, _ := s.UsageBySubscription()
	if total.TotalUpload != 17 || total.TotalDownload != 42 {
		t.Fatal("late sample rewound accounting", total.TotalUpload, total.TotalDownload)
	}
}

func TestTrafficTrackerStopCancelsInFlightSample(t *testing.T) {
	entered := make(chan struct{}, 1)
	aborted := make(chan struct{}, 1)
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			select {
			case aborted <- struct{}{}:
			default:
			}
		case <-time.After(5 * time.Second):
		}
	}))
	defer ctrl.Close()

	m := NewMihomoProcess(filepath.Join(t.TempDir(), "mihomo"), t.TempDir(), testPlatform(), nil, nil)
	m.mu.Lock()
	m.cmd = &exec.Cmd{}
	m.ports = RuntimePorts{ControllerPort: ctrl.Listener.Addr().(*net.TCPAddr).Port}
	m.mu.Unlock()
	tracker := NewTrafficTracker(func(int64, int64, string, int64, time.Time) {}, m)
	tracker.Start()

	// Trigger an immediate sample via routeHint.
	m.routeHint <- struct{}{}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight sample did not start")
	}

	start := time.Now()
	tracker.Stop()
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("TrafficTracker.Stop blocked on in-flight sample for %v", elapsed)
	}
	select {
	case <-aborted:
	case <-time.After(time.Second):
		t.Fatal("in-flight sample HTTP request was not canceled by Stop")
	}
}

func TestTrafficOverlappingFlushesRetainLaterReading(t *testing.T) {
	t.Parallel()
	started := make(chan int, 2)
	replies := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		started <- i
		select {
		case <-r.Context().Done():
			return
		case <-replies[i]:
		}
		fmt.Fprintf(w, `{"uploadTotal":%d,"downloadTotal":0}`, 10+5*i)
	}))
	defer server.Close()
	s := isolatedService(t, t.TempDir())
	attachMockRunningCore(t, s, server, "https://sub.invalid")
	s.tracker.Start()
	defer s.tracker.Stop()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 2)
	for i := range replies {
		go func() { done <- s.tracker.Flush(ctx) }()
		select {
		case id := <-started:
			if id != i {
				t.Fatal("unexpected sample", id)
			}
		case <-ctx.Done():
			t.Fatal("overlapping read blocked", ctx.Err())
		}
	}
	for _, reply := range replies {
		close(reply)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if total, _, _ := s.UsageBySubscription(); total.TotalUpload != 15 {
		t.Fatal("newer sample was discarded", total.TotalUpload)
	}
}

func TestModeBoundaryDuringQualityCheckpoint(t *testing.T) {
	t.Run("checkpoint", func(t *testing.T) { testModeBoundaryDuringHistoryWrite(t, false) })
	t.Run("measurement", func(t *testing.T) { testModeBoundaryDuringHistoryWrite(t, true) })
}

func testModeBoundaryDuringHistoryWrite(t *testing.T, measurement bool) {
	s := isolatedService(t, t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sample") == "final" {
			fmt.Fprintf(w, `{"uploadTotal":17,"downloadTotal":42,"selected":{%q:"old"}}`, SelectorName)
			return
		}
		fmt.Fprintf(w, `{"uploadTotal":8,"downloadTotal":23,"dials":{"old":{"Success":1,"At":%d}},"selected":{%q:"old"}}`, time.Now().UnixMilli()+1, SelectorName)
	}))
	defer srv.Close()
	attachMockRunningCore(t, s, srv, "https://sub.invalid")
	st := defaultSettings()
	st.LocalSubscriptionURL = "https://sub.invalid"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	st, err := s.settings.Read()
	if err != nil {
		t.Fatal(err)
	}
	profile := st.ActiveSubscription()
	s.mihomo.loadedProfileID = profile.ID
	s.mihomo.acceptedConfig = &acceptedConfig{}
	h := &subscriptionHistory{id: profile.ID, Version: 1, Scope: subscriptionScope(*profile)}
	h.Current.Nodes = []ProxyNode{{Name: "old"}}
	h.Current.Hash = fmt.Sprintf("%x", s.mihomo.acceptedConfig.content)
	s.history.active = h

	renaming, resume := make(chan struct{}), make(chan struct{})
	var blocked atomic.Bool
	rename := atomicRenameFn
	defer func() { atomicRenameFn = rename }()
	atomicRenameFn = func(old, next string) error {
		if next == historyPath(s.opts.DataDir, profile.ID) && !blocked.Swap(true) {
			close(renaming)
			<-resume
		}
		return rename(old, next)
	}
	sampled := make(chan struct{})
	checkpoint := s.tracker.onCheckpoint
	s.tracker.onCheckpoint = func() {
		close(sampled)
		checkpoint()
	}
	s.tracker.Start()
	defer s.tracker.Stop()
	done := make(chan error, 2)
	writes := 1
	if measurement {
		writes++
		go func() {
			s.rememberMeasurements(t.Context(), []NodeDelayResult{{Name: "old", Delay: 14, TestState: "tested"}}, nil)
			done <- nil
		}()
	} else {
		go func() { done <- s.tracker.Flush(t.Context()) }()
	}
	select {
	case <-renaming:
	case err := <-done:
		t.Fatal("expected history write", err)
	}
	if measurement {
		go func() { done <- s.tracker.Flush(t.Context()) }()
		select {
		case <-sampled:
		case <-time.After(time.Second):
			t.Error("sampling waited for measurement write")
		}
	}
	switched := make(chan struct{})
	go func() {
		stale := st
		stale.ActiveSubscriptionID = "previous"
		stale.Subscriptions = []SubscriptionProfile{{ID: "previous", Kind: "url", URL: "https://previous.invalid"}}
		s.subscriptionView(stale, false)
		s.tracker.beforeModeChange(t.Context())
		close(switched)
	}()
	select {
	case <-switched:
	case <-time.After(time.Second):
		t.Error("mode change waited for quality checkpoint")
	}
	close(resume)
	<-switched
	for range writes {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	s.checkpointQuality(true)
	persisted, err := loadHistory(historyPath(s.opts.DataDir, profile.ID), h.Scope)
	if err != nil || persisted.Current.Quality["old"].Dials != 1 || measurement && persisted.Current.Quality["old"].Tests != 1 {
		t.Fatal("incomplete quality", err, persisted.Current.Quality)
	}
	if up, down := s.TodayUsage(); up != 17 || down != 42 {
		t.Fatal("mode boundary was lost", up, down)
	}
	if node := s.Usage().NodeUsage.MostUsed; node == nil || node.Name != "old" || node.Upload != 17 || node.Download != 42 {
		t.Fatal("missing old route usage", node)
	}
}
