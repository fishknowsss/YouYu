package biz

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateBenchData(t *testing.T) {
	root := os.Getenv("PERF_SEED")
	if !filepath.IsAbs(root) || filepath.Base(root) != "large" {
		t.Fatal(root)
	}
	dir := filepath.Join(root, "v2")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(root, 0700))
	must(os.Mkdir(dir, 0700))
	settings := NewSettingsStore(dir)
	st, err := settings.Read()
	must(err)
	st.ActiveSubscriptionID = "lab"
	nodes := make([]ProxyNode, 4096)
	var doc strings.Builder
	fmt.Fprintln(&doc, "proxies:")
	for i := range nodes {
		nodes[i].Name = fmt.Sprintf("Local %04d %s", i, []string{"香港", "日本", "美国", "新加坡"}[i%4])
		fmt.Fprintf(&doc, "  - {name: %s, type: direct}\n", nodes[i].Name)
	}
	fmt.Fprintln(&doc, "rules: [\"MATCH,DIRECT\"]")
	raw := []byte(doc.String())
	profile := SubscriptionProfile{ID: "lab", Kind: "yaml", Name: "本机测试", ContentHash: subscriptionDigest(raw), NodeCount: len(nodes)}
	st.Subscriptions = []SubscriptionProfile{profile}
	st.Strategy = "manual"
	st.SelectedNode = nodes[87].Name
	st.FavoriteNodes = []string{nodes[85].Name, nodes[87].Name}
	must(settings.save(st))
	must(saveSubscriptionYAML(dir, profile, raw))
	must(writeJSONAtomic(historyPath(dir, profile.ID), &subscriptionHistory{Version: 1, Scope: subscriptionScope(profile), Current: subscriptionVersion{Hash: profile.ContentHash, Nodes: nodes, Selected: st.SelectedNode}}))
	ledger := proxyLedger{path: filepath.Join(dir, "proxy-usage.db")}
	defer ledger.close()
	usage := TrafficStore{filePath: filepath.Join(dir, "local-usage.json"), localOnly: true}
	must(usage.loadLocal())
	today := time.Now().In(beijingZone)
	now := time.Date(today.Year(), today.Month(), today.Day(), 1, 0, 0, 0, beijingZone)
	for day := 364; day >= 0; day-- {
		at := now.AddDate(0, 0, -day)
		b := proxyBatch{ID: newUUID()}
		for i := 0; i < 300; i++ {
			n := nodes[(i+day)%128].Name
			b.Rows = append(b.Rows, proxyRecord{Owner: profile.ID, App: fmt.Sprintf("App %02d", i%30), Domain: fmt.Sprintf("test-%05d.invalid", (day*300+i)%30000), Node: n, Hour: at.Unix()/3600 - int64(i%24), Up: 1000, Down: 40960})
		}
		must(ledger.commit(&b))
		applyUsageSample(usage.cached, profile.ID, 300000, 12288000, nodes[day%128].Name, 3600000, at)
	}
	must(usage.writeLocked(usage.cached))
	ledger.close()
	read, err := NewSettingsStore(dir).Read()
	must(err)
	s := &Service{opts: Options{DataDir: dir}, logs: NewDiagnosticLogBuffer()}
	list, _ := s.subscriptionView(read, true)
	if len(list) != 4096 || !list[87].Active || !read.DesktopPetEnabled || read.AutoConnectOnLaunch {
		t.Fatalf("read %d, selected %s, auto %v", len(list), read.SelectedNode, read.AutoConnectOnLaunch)
	}
	restored := TrafficStore{filePath: usage.filePath, localOnly: true}
	must(restored.loadLocal())
	if len(restored.cached.Daily) != 365 {
		t.Fatalf("days %d", len(restored.cached.Daily))
	}
	t.Logf("verified %d nodes %d days %d rows", len(list), len(restored.cached.Daily), 365*300)
}
