package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSubscriptionUserinfoPersistenceLocalAndCloud(t *testing.T) {
	dir := t.TempDir()
	var subAUserinfo atomic.Value
	subAUserinfo.Store("upload=100; download=200; total=1000; expire=1900000000")
	var subAETag atomic.Value
	subAETag.Store(`"etag-a-1"`)
	var subAOmitHeaderOn304 atomic.Bool

	subServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/subA":
			etag := subAETag.Load().(string)
			w.Header().Set("ETag", etag)
			if r.Header.Get("If-None-Match") == etag {
				if !subAOmitHeaderOn304.Load() {
					w.Header().Set("Subscription-Userinfo", subAUserinfo.Load().(string))
				}
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Subscription-Userinfo", subAUserinfo.Load().(string))
			_, _ = w.Write([]byte("proxies:\n  - {name: JP-A, type: direct}\n"))
		case "/subB":
			w.Header().Set("Subscription-Userinfo", "upload=50; download=150; total=5000; expire=1950000000")
			_, _ = w.Write([]byte("proxies:\n  - {name: HK-B, type: direct}\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer subServer.Close()

	svc, err := NewService(Options{
		DataDir:      dir,
		ResourcesDir: t.TempDir(),
		AppVersion:   "2.3.5",
		Platform:     testPlatform(),
	})
	if err != nil {
		t.Fatal(err)
	}

	urlA := subServer.URL + "/subA"
	urlB := subServer.URL + "/subB"

	// Create two local URL subscriptions A (active) and B.
	snap := callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"订阅A","kind":"url","url":%q,"activate":true}]`, urlA))
	subAID := snap.ActiveSubscriptionID
	snap = callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"订阅B","kind":"url","url":%q,"activate":false}]`, urlB))
	var subBID string
	for _, p := range snap.Subscriptions {
		if p.URL == urlB {
			subBID = p.ID
		}
	}
	if subAID == "" || subBID == "" {
		t.Fatalf("failed to create profiles: %+v", snap.Subscriptions)
	}

	// Simulate fetching both subscriptions and recording accepted metadata.
	respA, err := fetchSubscription(context.Background(), urlA, nil, "")
	if err != nil || respA.userinfo == nil {
		t.Fatalf("fetch subA failed: %v %+v", err, respA)
	}
	svc.mihomo.mu.Lock()
	svc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlA, userinfo: respA.userinfo, nodeCount: 1, fetched: true, at: time.Now()}
	svc.mihomo.mu.Unlock()
	st, _ := svc.CurrentSettings()
	svc.recordAcceptedSubscriptionMetadata(st)

	respB, err := fetchSubscription(context.Background(), urlB, nil, "")
	if err != nil || respB.userinfo == nil {
		t.Fatalf("fetch subB failed: %v %+v", err, respB)
	}
	svc.mihomo.mu.Lock()
	svc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlB, userinfo: respB.userinfo, nodeCount: 1, fetched: true, at: time.Now()}
	svc.mihomo.mu.Unlock()
	svc.recordAcceptedSubscriptionMetadata(st)

	// Switch to B -> immediately returns B's cached userinfo.
	snap = callSnapshot(t, svc, "selectSubscriptionProfile", fmt.Sprintf(`[%q]`, subBID))
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 5000 || *snap.SubscriptionUserinfo.Download != 150 {
		t.Fatalf("switching to subB did not expose cached userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Close & recreate Service (disconnected) -> immediately shows subB's cached userinfo.
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewService(Options{
		DataDir:      dir,
		ResourcesDir: t.TempDir(),
		AppVersion:   "2.3.5",
		Platform:     testPlatform(),
	})
	if err != nil {
		t.Fatal(err)
	}
	snap = callSnapshot(t, reopened, "getSnapshot", "[]")
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 5000 {
		t.Fatalf("reopened disconnected snapshot missing subB userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Switch back to A -> immediately shows A's cached userinfo.
	snap = callSnapshot(t, reopened, "selectSubscriptionProfile", fmt.Sprintf(`[%q]`, subAID))
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 1000 || *snap.SubscriptionUserinfo.Download != 200 {
		t.Fatalf("switching back to subA lost cached userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Simulate 304 Not Modified without Subscription-Userinfo header -> preserves cached userinfo.
	subAOmitHeaderOn304.Store(true)
	reopened.mihomo.mu.Lock()
	reopened.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlA, userinfo: nil, fetched: true, at: time.Now()}
	reopened.mihomo.mu.Unlock()
	st, _ = reopened.CurrentSettings()
	reopened.recordAcceptedSubscriptionMetadata(st)
	snap = callSnapshot(t, reopened, "getSnapshot", "[]")
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 1000 || *snap.SubscriptionUserinfo.Download != 200 {
		t.Fatalf("304 without header wiped cached userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Refresh updates cached userinfo on disk.
	subAUserinfo.Store("upload=300; download=450; total=2000; expire=1900000000")
	subAETag.Store(`"etag-a-2"`)
	respA2, err := fetchSubscription(context.Background(), urlA, nil, "")
	if err != nil || respA2.userinfo == nil {
		t.Fatalf("second fetch subA failed: %v", err)
	}
	reopened.mihomo.mu.Lock()
	reopened.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlA, userinfo: respA2.userinfo, nodeCount: 1, fetched: true, at: time.Now()}
	reopened.mihomo.mu.Unlock()
	reopened.recordAcceptedSubscriptionMetadata(st)
	snap = callSnapshot(t, reopened, "getSnapshot", "[]")
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 2000 || *snap.SubscriptionUserinfo.Download != 450 {
		t.Fatalf("refresh did not update cached userinfo: %+v", snap.SubscriptionUserinfo)
	}
	if fresh := newSubscriptionUserinfoStore(dir).Get(urlA); fresh == nil || *fresh.Total != 2000 {
		t.Fatalf("updated userinfo not persisted to subscription-userinfo.json: %+v", fresh)
	}

	// Delete subB -> cleans up subB cache while keeping subA cache.
	callSnapshot(t, reopened, "deleteSubscriptionProfile", fmt.Sprintf(`[%q]`, subBID))
	if got := newSubscriptionUserinfoStore(dir).Get(urlB); got != nil {
		t.Fatalf("deleted subB userinfo cache not pruned: %+v", got)
	}
	if got := newSubscriptionUserinfoStore(dir).Get(urlA); got == nil || *got.Total != 2000 {
		t.Fatalf("deleting subB affected subA userinfo cache: %+v", got)
	}

	// Change subA's URL to a new URL -> cleans up old urlA cache and clears displayed userinfo.
	urlC := subServer.URL + "/subC"
	snap = callSnapshot(t, reopened, "saveSubscriptionProfile", fmt.Sprintf(`[{"id":%q,"name":"订阅A","kind":"url","url":%q,"activate":true}]`, subAID, urlC))
	if snap.SubscriptionUserinfo != nil {
		t.Fatalf("changing URL left stale userinfo in snapshot: %+v", snap.SubscriptionUserinfo)
	}
	if got := newSubscriptionUserinfoStore(dir).Get(urlA); got != nil {
		t.Fatalf("changing URL did not prune old urlA cache: %+v", got)
	}

	// Clearing default single subscription URL via saveSettings cleans up its cache too.
	clearDir := t.TempDir()
	clearSvc, err := NewService(Options{DataDir: clearDir, ResourcesDir: t.TempDir(), AppVersion: "2.3.5", Platform: testPlatform()})
	if err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, clearSvc, "saveSettings", fmt.Sprintf(`[{"subscriptionUrl":%q},"advanced-save"]`, urlA))
	clearSvc.mihomo.mu.Lock()
	clearSvc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlA, userinfo: respA.userinfo, nodeCount: 1, fetched: true, at: time.Now()}
	clearSvc.mihomo.mu.Unlock()
	cst, _ := clearSvc.CurrentSettings()
	clearSvc.recordAcceptedSubscriptionMetadata(cst)
	if got := newSubscriptionUserinfoStore(clearDir).Get(urlA); got == nil {
		t.Fatal("expected cached userinfo before clearing subscriptionUrl")
	}
	snap = callSnapshot(t, clearSvc, "saveSettings", `[{"subscriptionUrl":""},"advanced-save"]`)
	if snap.SubscriptionUserinfo != nil {
		t.Fatalf("clearing subscriptionUrl left userinfo in snapshot: %+v", snap.SubscriptionUserinfo)
	}
	if got := newSubscriptionUserinfoStore(clearDir).Get(urlA); got != nil {
		t.Fatalf("clearing subscriptionUrl did not clean up cache: %+v", got)
	}
	_ = clearSvc.Close()

	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSaveSubscriptionProfileWhileRunningCreatesOnce(t *testing.T) {
	subEntered := make(chan struct{}, 1)
	releaseFetch := make(chan struct{})
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub-b" {
			select {
			case subEntered <- struct{}{}:
			default:
			}
			<-releaseFetch
		}
		_, _ = io.WriteString(w, "proxies:\n  - {name: JP-01, type: direct}\n  - {name: HK-01, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [JP-01, HK-01]}\nrules: [\"MATCH,节点选择\"]\n")
	}))
	defer subSrv.Close()

	ctrl := newMockController(t, nil)
	svc := isolatedService(t, t.TempDir())
	callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"订阅 A","kind":"url","url":%q,"activate":true}]`, subSrv.URL+"/sub-a"))
	attachMockRunningCore(t, svc, ctrl, subSrv.URL+"/sub-a")

	type res struct {
		snap AppSnapshot
		err  error
	}
	done := make(chan res, 1)
	go func() {
		raw, err := svc.Dispatch(context.Background(), "saveSubscriptionProfile", []byte(fmt.Sprintf(`[{"name":"订阅 B","kind":"url","url":%q,"activate":true}]`, subSrv.URL+"/sub-b")))
		if err != nil {
			done <- res{err: err}
			return
		}
		var snap AppSnapshot
		err = json.Unmarshal(raw, &snap)
		done <- res{snap: snap, err: err}
	}()

	select {
	case <-subEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("saveSubscriptionProfile did not start fetch")
	}
	// Perform an unrelated non-activating profile add while lifecycleMu is unlocked during fetch.
	callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"手工备用","kind":"manual","nodeLinks":"socks5://127.0.0.1:1#M1","activate":false}]`)
	close(releaseFetch)

	r := <-done
	if r.err != nil {
		t.Fatalf("saveSubscriptionProfile while running failed: %v", r.err)
	}
	if len(r.snap.Subscriptions) != 3 {
		t.Fatalf("expected 3 distinct subscriptions, got %+v", r.snap.Subscriptions)
	}
	if r.snap.SubscriptionURL != subSrv.URL+"/sub-b" {
		t.Fatalf("new profile not activated: active=%s url=%q", r.snap.ActiveSubscriptionID, r.snap.SubscriptionURL)
	}
	var countB int
	for _, p := range r.snap.Subscriptions {
		if p.Name == "订阅 B" {
			countB++
		}
	}
	if countB != 1 {
		t.Fatalf("expected exactly one 订阅 B profile, got %d", countB)
	}
}

func TestDeleteSubscriptionProfileUnlockedFetchAndDegradeError(t *testing.T) {
	fetchEntered := make(chan struct{}, 1)
	releaseFetch := make(chan struct{})
	var failNext atomic.Bool
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub-next" {
			select {
			case fetchEntered <- struct{}{}:
			default:
			}
			<-releaseFetch
			if failNext.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
		}
		_, _ = io.WriteString(w, "proxies:\n  - {name: JP-01, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [JP-01]}\nrules: [\"MATCH,节点选择\"]\n")
	}))
	defer subSrv.Close()

	ctrl := newMockController(t, nil)
	svc := isolatedService(t, t.TempDir())
	first := callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"主订阅","kind":"url","url":%q,"activate":true}]`, subSrv.URL+"/sub-main"))
	callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"备用订阅","kind":"url","url":%q,"activate":false}]`, subSrv.URL+"/sub-next"))
	mainID := first.ActiveSubscriptionID
	attachMockRunningCore(t, svc, ctrl, subSrv.URL+"/sub-main")

	failNext.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := svc.Dispatch(context.Background(), "deleteSubscriptionProfile", []byte(fmt.Sprintf(`[%q]`, mainID)))
		done <- err
	}()

	select {
	case <-fetchEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("deleteSubscriptionProfile did not fetch fallback subscription")
	}

	// lifecycleMu must be released while fetching the fallback subscription.
	modeDone := make(chan error, 1)
	go func() {
		_, err := svc.Dispatch(context.Background(), "setMode", []byte(`["global"]`))
		modeDone <- err
	}()
	select {
	case err := <-modeDone:
		if err != nil {
			t.Fatalf("setMode failed while delete fetch unlocked: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("deleteSubscriptionProfile held lifecycleMu across network fetch")
	}

	close(releaseFetch)
	err := <-done
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected degradation error to be propagated, got %v", err)
	}
	if svc.isRunning() {
		t.Fatal("core should have degraded to stopped after failed switch on delete")
	}
	st, readErr := svc.settings.Read()
	if readErr != nil || len(st.Subscriptions) != 1 || st.Subscriptions[0].Name != "备用订阅" {
		t.Fatalf("deleted subscription not committed on degradation: %+v err=%v", st.Subscriptions, readErr)
	}
}

func TestQuotaPaceUsesAcceptedProviderReadingsAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	store := newSubscriptionUserinfoStore(dir)
	const url = "https://example.test/plan"
	start := time.Unix(1800000000, 0)
	read := func(source string, hours int, header string) *SubscriptionPace {
		t.Helper()
		if _, err := store.Set(source, parseSubscriptionUserinfo(header), start.Add(time.Duration(hours)*time.Hour)); err != nil {
			t.Fatal(err)
		}
		_, pace := store.snapshot(source)
		return pace
	}
	const first = "total=10000; upload=50; download=100; expire=1900000000"
	const next = "total=10000; upload=70; download=280; expire=1900000000"
	if read(url, 0, first) != nil || read(url, 8, next) != nil || read(url, 24, "") != nil {
		t.Fatal("short interval or missing header produced an estimate")
	}
	store = newSubscriptionUserinfoStore(dir)
	if read(url+"-other", 48, next) != nil {
		t.Fatal("another subscription inherited the estimate")
	}
	pace := read(url, 48, next)
	if pace == nil || pace.DailyBytes != 100 || pace.ElapsedSeconds != 172800 || pace.ObservedAt != start.Unix()+172800 {
		t.Fatalf("unexpected estimate %+v", pace)
	}
	store = newSubscriptionUserinfoStore(dir)
	if got := read(url, 54, ""); got == nil || *got != *pace {
		t.Fatalf("missing header advanced the clock %+v", got)
	}
	if read(url, 60, "total=10000; upload=10; download=900; expire=1900000000") != nil {
		t.Fatal("counter reset hidden by larger download")
	}
	if read(url, 90, "total=20000; upload=10; download=900; expire=1900000000") != nil {
		t.Fatal("plan change retained old interval")
	}
	if read(url, 120, "total=20000; upload=10; download=900; expire=1910000000") != nil {
		t.Fatal("renewal retained old interval")
	}
	if zero := read(url, 144, "total=20000; upload=10; download=900; expire=1910000000"); zero == nil || zero.DailyBytes != 0 {
		t.Fatal("unchanged counters must yield zero usage")
	}
	if err := store.RetainOnly(url + "-other"); err != nil {
		t.Fatal(err)
	}
	if read(url, 200, first) != nil {
		t.Fatal("removed subscription retained history")
	}
}
