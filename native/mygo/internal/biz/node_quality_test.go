package biz

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestSelectionQualityExpiresAvoidsFlappingAndSeparatesTests(t *testing.T) {
	now := time.Now()
	q := routeQuality{}.observe(dialTotals{Success: 4, Failed: 6, Timeout: 6, ElapsedMS: 400, SquaredMS: 50000, At: now.UnixMilli()}, dialTotals{})
	if q.Dials != 10 || q.Connect != 100 || q.Variation != 50 || q.Timeouts != 0.6 {
		t.Fatal("bad aggregate", q)
	}
	q = q.test(NodeDelayResult{Delay: 20}, now.UnixMilli()).test(NodeDelayResult{Delay: 120}, now.UnixMilli())
	if q.Jitter <= 0 || q.Dials != 10 || q.Connect != 100 {
		t.Fatal("probe contaminated real connections", q)
	}
	m := &MihomoProcess{delayCache: map[string]nodeDelay{
		"fast":   {ms: 18, successes: 2, targets: 2, checkedAt: now.UnixNano()},
		"steady": {ms: 35, successes: 2, targets: 2, checkedAt: now.UnixNano()},
	}}
	nodes := []ProxyNode{{Name: "fast"}, {Name: "steady", Active: true}}
	policy := NodeSelectionPolicy{history: map[string]selectionHistory{"fast": {quality: q, mbps: 1000}}}
	if got := m.pickBest(nodes, policy, false); got != "steady" {
		t.Fatal("bandwidth hid outage", got)
	}
	q.DialAt = now.Add(-25 * time.Hour).UnixMilli()
	q.TestAt = q.DialAt
	policy.history["fast"] = selectionHistory{quality: q}
	if got := m.pickBest(nodes, policy, false); got != "fast" {
		t.Fatal("expired quality steered route", got)
	}
	m.delayCache["fast"] = nodeDelay{ms: 30, successes: 2, targets: 2, checkedAt: now.UnixNano()}
	if got := m.pickBest(nodes, policy, false); got != "steady" {
		t.Fatal("minor difference caused churn", got)
	}
	m.delayCache["steady"] = nodeDelay{ms: 5, successes: 1, targets: 2, checkedAt: now.UnixNano()}
	if got := m.pickBest(nodes, policy, false); got != "fast" {
		t.Fatal("partial failure outranked verified result", got)
	}
}

func TestLiveQualityHistoryAndAISettings(t *testing.T) {
	t.Parallel()
	var removeJP atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sub" {
			fmt.Fprint(w, "ok")
			return
		}
		jp, ref := "  - {name: 日本 01, type: direct}\n", ", 日本 01"
		if removeJP.Load() {
			jp, ref = "", ""
		}
		fmt.Fprintf(w, `proxies:
  - {name: 香港 01, type: direct}
  - {name: 美国 01, type: direct}
%sproxy-groups:
  - {name: 节点选择, type: select, proxies: [香港 01, 美国 01%s]}
  - {name: AI, type: select, proxies: [REJECT]}
rules: ["MATCH,节点选择"]
`, jp, ref)
	}))
	t.Cleanup(srv.Close)
	s, _ := realCore(t)
	seedLocalRulesets(t, s)
	st := defaultSettings()
	st.LocalSubscriptionURL = srv.URL + "/sub"
	st.Strategy, st.SelectedNode, st.AIExit, st.AINode = "manual", "香港 01", "fixed", "日本 01"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	check := func(snap AppSnapshot, main, exit string) {
		t.Helper()
		groups, err := s.mihomo.readGroups(t.Context())
		if err != nil || groups["AI"].Now != "REJECT" || snap.CurrentNode != main {
			t.Fatal("disturbed subscription", err, groups["AI"], snap.CurrentNode)
		}
		var got string
		for _, v := range snap.Network.Exits {
			if v.Service == "AI" {
				got = v.Node
			}
		}
		if got != exit {
			t.Fatalf("main=%q services=%+v expected AI=%q selector=%+v fallback=%+v", main, snap.Network.Exits, exit, groups[aiSelectorAlias], groups[aiFallbackGroupName])
		}
	}
	check(callSnapshot(t, s, "start", "[]"), "香港 01", "日本 01")
	check(callSnapshot(t, s, "selectNode", `["美国 01"]`), "美国 01", "日本 01")
	check(callSnapshot(t, s, "saveSettings", `[{"aiExit":"follow"}]`), "美国 01", "")
	if _, err := s.Dispatch(t.Context(), "saveSettings", []byte(`[{"aiExit":"fixed","aiNode":"missing"}]`)); err == nil {
		t.Fatal("accepted obsolete AI exit")
	}
	check(callSnapshot(t, s, "saveSettings", `[{"aiExit":"fixed","aiNode":"日本 01"}]`), "美国 01", "日本 01")
	callSnapshot(t, s, "setMode", `["global"]`)
	// Keep the next dial sample pending until the live subscription changes.
	s.history.mu.Lock()
	s.history.saved = time.Now()
	s.history.mu.Unlock()
	u, _ := url.Parse(s.proxyURL())
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}}
	for range 3 {
		resp, err := client.Get(srv.URL + "/ok")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	if err := s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, err := s.settings.Read()
	if err != nil {
		t.Fatal(err)
	}
	policy := s.selectionPolicy(st)
	if q := policy.history["美国 01"].quality; q.Dials != 3 || q.Failures != 0 {
		t.Fatal("dials missing or counted twice", q)
	}
	callSnapshot(t, s, "setMode", `["rule"]`)
	old := st.ActiveSubscription()
	callSnapshot(t, s, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"other","kind":"url","url":%q,"allowLocal":true,"activate":true}]`, srv.URL+"/sub?other"))
	h, err := loadHistory(historyPath(s.opts.DataDir, old.ID), subscriptionScope(*old))
	if err != nil || h.Current.Quality["美国 01"].Dials != 3 {
		t.Fatal("unsaved dials lost across subscriptions", err, h.Current.Quality)
	}
	callSnapshot(t, s, "selectSubscriptionProfile", fmt.Sprintf(`[%q]`, old.ID))
	callSnapshot(t, s, "stop", "[]")
	s = reopenDelivery(t, s)
	check(callSnapshot(t, s, "start", "[]"), "美国 01", "日本 01")
	if q := s.selectionPolicy(st).history["美国 01"].quality; q.Dials != 3 {
		t.Fatal("history lost on reconnect", q)
	}
	removeJP.Store(true)
	check(callSnapshot(t, s, "updateSubscription", "[]"), "美国 01", "")
	if q := s.selectionPolicy(st).history["美国 01"].quality; q.Dials != 0 {
		t.Fatal("old identity used on changed source", q)
	}
}

func TestMixedAICandidates(t *testing.T) {
	cfg := map[string]any{"proxy-providers": map[string]any{" provider ": map[string]any{}}}
	cfg["proxies"] = []any{map[string]any{"name": "香港 01"}, map[string]any{"name": "日本 01"}}
	c := collectServiceCandidates(cfg, nil)
	g := buildAIFallbackGroup(c.ai, c.providers)
	if !slices.Equal(stringSliceField(g["proxies"]), []string{"日本 01"}) || !slices.Equal(stringSliceField(g["use"]), []string{" provider "}) || g["exclude-filter"] == "" {
		t.Fatal("mixed source lost candidates", g)
	}
	st := defaultSettings()
	st.AIExit, st.AINode = "fixed", "日本 01"
	groups := map[string]mihomoProxyItem{aiGroupName: {Hidden: true, Type: "Selector", Now: SelectorName, All: []string{SelectorName, "日本 01"}}}
	if _, want := aiTarget(groups, "香港 01", st); want != "日本 01" {
		t.Fatal("fixed exit depends on optional group", want)
	}
	st.AIExit = "auto"
	if _, want := aiTarget(groups, "香港 01", st); want != "日本 01" {
		t.Fatal("missing backup group stranded an eligible exit", want)
	}
}

func TestAutomaticPreferencesAndDisabledRecovery(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	var probes atomic.Int32
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("timeout") != "" {
			probes.Add(1)
		}
		return false
	})
	attachMockRunningCore(t, s, ctrl, "https://sub.invalid")
	st := defaultSettings()
	st.AutoFailover = false
	st.LocalSubscriptionURL = "https://sub.invalid"
	st.AutoFavoritesOnly = true
	st.FavoriteNodes = []string{"HK-01"}
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	s.lastNode = "JP-01"
	s.recoverFailedRoute("JP-01", time.Now().UnixMilli())
	if probes.Load() != 0 || !s.mihomo.failover.nextCheck.IsZero() {
		t.Fatal("disabled recovery started work")
	}
	now := time.Now().UnixNano()
	s.mihomo.delayCache["JP-01"] = nodeDelay{ms: 2, successes: 2, checkedAt: now}
	s.mihomo.delayCache["HK-01"] = nodeDelay{ms: 88, successes: 2, checkedAt: now}
	policy := s.selectionPolicy(st)
	if policy.PreferredRegion != "" {
		t.Fatal("default region restricted")
	}
	name, _, err := s.mihomo.chooseAutomatic(context.Background(), policy, nil)
	if err != nil || name != "HK-01" {
		t.Fatal(name, err)
	}
	st.FavoriteNodes = nil
	if _, _, err := s.mihomo.chooseAutomatic(t.Context(), s.selectionPolicy(st), nil); err == nil {
		t.Fatal("escaped empty favorites filter")
	}
}
