package biz

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPortableBackup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := isolatedService(t, dir)
	defer src.Close()
	st := defaultSettings()
	raw := []byte("proxies: [{name: sample, type: direct}]")
	p := SubscriptionProfile{Kind: "yaml", ID: "file", Name: "private-profile", ContentHash: subscriptionDigest(raw)}
	st.Subscriptions = []SubscriptionProfile{p, {Kind: "url", ID: "second", Name: "other", URL: "https://example.test/secret-subscription"}}
	st.ActiveSubscriptionID = p.ID
	st.Strategy = "manual"
	st.AIExit = "fixed"
	st.AINode = "sample"
	st.SelectedNode = "sample"
	st.DesktopPetEnabled = false
	st.UpdateProxyOnly = true
	st.FavoriteNodes = []string{"sample"}
	st.SubscriptionPreferences = map[string]SubscriptionPreference{"second": {Strategy: "auto", FavoriteNodes: []string{"test"}}}
	if err := saveSubscriptionYAML(dir, p, raw); err != nil {
		t.Fatal(err)
	}
	if err := src.settings.save(st); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.youyu")
	ctx := context.Background()
	const pass = "test-password-备份"
	if err := src.ExportBackup(ctx, pass, path); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil || bytes.Contains(file, []byte("example.test")) || bytes.Contains(file, []byte("private-profile")) {
		t.Fatal("invalid envelope", err)
	}
	other := isolatedService(t, t.TempDir())
	defer other.Close()
	before, _ := other.settings.Read()
	if _, err = other.PreviewBackup(ctx, "wrong-password", path); err == nil {
		t.Fatal("accepted wrong password")
	}
	file[len(file)-1] ^= 1
	if _, err = decryptBackup(file, pass); err == nil {
		t.Fatal("accepted corrupted backup")
	}
	preview, err := other.PreviewBackup(ctx, pass, path)
	if err != nil || preview.Profiles != 2 || preview.Favorites != 2 {
		t.Fatal(preview, err)
	}
	if now, _ := other.settings.Read(); !settingsEqual(before, now) {
		t.Fatal("preview changed state")
	}
	if _, err = other.restoreBackup(ctx, "invalid-token"); err == nil {
		t.Fatal("accepted wrong token")
	}
	if _, err = other.restoreBackup(ctx, preview.Token); err != nil {
		t.Fatal(err)
	}
	actual, err := other.settings.Read()
	if err != nil || actual.SelectedNode != "sample" || actual.AINode != "sample" || actual.DesktopPetEnabled || !actual.UpdateProxyOnly || actual.ControllerSecret != before.ControllerSecret || actual.ControllerSecret == st.ControllerSecret {
		t.Fatal("wrong preferences or identity", err)
	}
	if data, err := readSubscriptionYAML(other.opts.DataDir, p); err != nil || !bytes.Equal(data, raw) {
		t.Fatal("missing YAML", err)
	}
	if _, err = other.restoreBackup(ctx, preview.Token); err == nil {
		t.Fatal("replayed token")
	}
	same := filepath.Join(t.TempDir(), "same.youyu")
	const otherPass = "different-test-password"
	if err = other.ExportBackup(ctx, otherPass, same); err != nil {
		t.Fatal(err)
	}
	other.saveAcceptedProfile("second", &subscriptionAcceptedMeta{
		sourceKey: st.Subscriptions[1].URL, fetched: true, at: time.Now(), nodeCount: 2,
		userinfo: &SubscriptionUserinfo{Total: new(int64(900))},
	})
	unchanged, err := other.PreviewBackup(ctx, otherPass, same)
	if err != nil || !unchanged.Unchanged || unchanged.Token != "" {
		t.Errorf("unchanged backup offered a restore with a new password: %v", err)
	}
	point, err := other.PreviewBackup(ctx, pass, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = other.restoreBackup(ctx, point.Token); err != nil {
		t.Fatal(err)
	}
	saved, err := other.settings.Read()
	if err != nil || !settingsEqual(saved, before) {
		t.Fatal("rollback changed original settings", err)
	}
	if _, err := os.Stat(other.backupPath()); err != nil {
		t.Fatal(err)
	}
}

func TestBackupRestoreFailure(t *testing.T) {
	t.Parallel()
	s := isolatedService(t, t.TempDir())
	defer s.Close()
	st, _ := s.settings.Read()
	data, err := makePortable(s.opts.DataDir, st)
	if err != nil {
		t.Fatal(err)
	}
	data.Features.AutoConnectOnLaunch = true
	rawSource := []byte("proxies: [{name: local, type: direct}]")
	profile := SubscriptionProfile{ID: "local", Name: "local", Kind: "yaml", ContentHash: subscriptionDigest(rawSource)}
	data.ActiveID, data.Profiles, data.Sources[profile.ID] = profile.ID, []SubscriptionProfile{profile}, rawSource
	const password = "test-password-12345"
	raw, err := encryptBackup(data, password)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.youyu")
	if err = writeFileAtomic(path, raw); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewBackup(t.Context(), password, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(s.backupPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.restoreBackup(t.Context(), preview.Token); err == nil {
		t.Fatal("restored without rollback point")
	}
	if now, _ := s.settings.Read(); !settingsEqual(now, st) {
		t.Fatal("failure changed settings")
	}
	checkSavedSources(t, s.opts.DataDir, 0)
}

func TestRestorePointCommitAndInterruption(t *testing.T) {
	t.Parallel()
	s := isolatedService(t, t.TempDir())
	before, _ := s.settings.Read()
	target := cloneSettings(before)
	target.AutoConnectOnLaunch = !target.AutoConnectOnLaunch
	const pass = "test-recovery-pass"
	original, err := makePortable(s.opts.DataDir, target)
	if err != nil {
		t.Fatal(err)
	}
	point, err := encryptBackup(original, pass)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(s.backupPath(), point); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewBackup(t.Context(), pass, "")
	if err != nil {
		t.Fatal(err)
	}
	old := s.settings.filePath
	s.settings.filePath = s.opts.DataDir
	_, err = s.restoreBackup(t.Context(), preview.Token)
	s.settings.filePath = old
	if err == nil {
		t.Fatal("ignored failed primary write")
	}
	saved, err := os.ReadFile(s.backupPath())
	if err != nil || !bytes.Equal(saved, point) {
		t.Fatal("failed restore destroyed its own rollback input", err)
	}
	if _, err := os.Stat(s.stagedBackupPoint(target)); !os.IsNotExist(err) {
		t.Fatal("abandoned staging file", err)
	}

	_, replacement, err := s.currentBackup(pass)
	if err != nil {
		t.Fatal(err)
	}
	if err = writeFileAtomic(s.stagedBackupPoint(target), replacement); err != nil {
		t.Fatal(err)
	}
	s.recoverBackupPoint(before)
	if saved, err := os.ReadFile(s.backupPath()); err != nil || !bytes.Equal(saved, point) {
		t.Fatal("pre-commit interruption advanced rollback point", err)
	}
	if err = s.settings.save(target); err != nil {
		t.Fatal(err)
	}
	fresh, err := NewSettingsStore(s.opts.DataDir).Read()
	if err != nil {
		t.Fatal(err)
	}
	s.recoverBackupPoint(fresh)
	if saved, err := os.ReadFile(s.backupPath()); err != nil || !bytes.Equal(saved, replacement) {
		t.Fatal("post-commit interruption failed to advance rollback point", err)
	}
}

func TestBackupRemapsForeignSourceIDs(t *testing.T) {
	t.Parallel()
	s := isolatedService(t, t.TempDir())
	initial, err := s.settings.Update(AppSettingsInput{SubscriptionURL: new("https://one.example/a")})
	if err != nil {
		t.Fatal(err)
	}
	initial.Subscriptions = append(initial.Subscriptions, SubscriptionProfile{ID: "manual", Kind: "manual", Name: "old", NodeLinks: "socks5://127.0.0.1:5555#old"})
	if err = s.settings.save(initial); err != nil {
		t.Fatal(err)
	}
	s.recordTraffic(22, 33, "from A", 500, time.Now())
	next, err := applySettings(defaultSettings(), AppSettingsInput{SubscriptionURL: new("https://two.example/b")})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("socks5://127.0.0.1:7890#origin")
	p := &next.Subscriptions[0]
	p.ContentHash = subscriptionDigest(raw)
	origin := t.TempDir()
	if err := saveSubscriptionYAML(origin, *p, raw); err != nil {
		t.Fatal(err)
	}
	next.Subscriptions = append(next.Subscriptions, SubscriptionProfile{ID: "manual", Kind: "manual", Name: "new", NodeLinks: "socks5://127.0.0.1:8888#new"})
	second := *p
	second.ID, second.Name = "sub-2", "other route"
	next.Subscriptions = append(next.Subscriptions, second)
	if err := saveSubscriptionYAML(origin, second, raw); err != nil {
		t.Fatal(err)
	}
	next.SubscriptionPreferences = map[string]SubscriptionPreference{"manual": {Strategy: "manual", SelectedNode: "new"}}
	portable, err := makePortable(origin, next)
	if err != nil {
		t.Fatal(err)
	}
	const pass = "test-source-password"
	backup, err := encryptBackup(portable, pass)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.youyu")
	if err = writeFileAtomic(path, backup); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewBackup(t.Context(), pass, path)
	if err != nil {
		t.Fatal(err)
	}
	s.mihomo.acceptedConfig = &acceptedConfig{cachePath: filepath.Join(s.mihomo.workDir(), subscriptionCacheName(next.SubscriptionURL))}
	snap, err := s.restoreBackup(t.Context(), preview.Token)
	if err != nil {
		t.Fatal(err)
	}
	if s.mihomo.acceptedConfig != nil {
		t.Fatal("stale validation receipt survived backup import")
	}
	if snap.ActiveSubscriptionID == initial.ActiveSubscriptionID || snap.SubscriptionTraffic == nil || snap.SubscriptionTraffic.TotalUpload != 0 || snap.SubscriptionTraffic.NodeUsage.MostUsed != nil || snap.Traffic.TotalUpload != 22 {
		t.Fatal("import inherited another source's usage or changed global totals")
	}
	after, err := s.settings.Read()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := readSubscriptionYAML(s.opts.DataDir, *after.ActiveSubscription())
	if err != nil || !bytes.Equal(raw, saved) {
		t.Fatal("lost a rolled-back links-only URL", err)
	}
	if id := after.Subscriptions[1].ID; id == "manual" || after.SubscriptionPreferences[id].SelectedNode != "new" {
		t.Fatal("rekeying lost inactive preferences")
	}
	s.recordTraffic(7, 8, "from B", 500, time.Now())
	callSnapshot(t, s, "toggleFavoriteNode", `["origin"]`)
	again, err := s.PreviewBackup(t.Context(), pass, path)
	if err != nil {
		t.Fatal(err)
	}
	reimport, err := s.restoreBackup(t.Context(), again.Token)
	if err != nil {
		t.Fatal(err)
	}
	if reimport.Subscriptions[1].ID != after.Subscriptions[1].ID || reimport.Subscriptions[2].ID != second.ID {
		t.Fatal("lost inactive identities on reimport")
	}
	if reimport.ActiveSubscriptionID != snap.ActiveSubscriptionID || reimport.SubscriptionTraffic.TotalUpload != 7 || reimport.Traffic.TotalUpload != 29 || len(reimport.FavoriteNodes) != 0 {
		t.Fatalf("reimport of same backup changed usage: id %s -> %s, scoped %d, total %d", snap.ActiveSubscriptionID, reimport.ActiveSubscriptionID, reimport.SubscriptionTraffic.TotalUpload, reimport.Traffic.TotalUpload)
	}
}

func TestLegacyBackupCanRestoreWithoutTruncatingProfiles(t *testing.T) {
	st := defaultSettings()
	for i := range maxSubscriptionProfiles + 1 {
		st.Subscriptions = append(st.Subscriptions, SubscriptionProfile{ID: fmt.Sprintf("local-%d", i), Kind: "url", Name: "entry", URL: fmt.Sprintf("https://example.org/%d", i)})
	}
	st.ActiveSubscriptionID = st.Subscriptions[maxSubscriptionProfiles].ID
	data, err := makePortable(t.TempDir(), st)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := data.settings()
	if err != nil || len(loaded.Subscriptions) != len(st.Subscriptions) || loaded.ActiveSubscriptionID != st.ActiveSubscriptionID {
		t.Fatal("legacy list did not survive rollback", err)
	}
}
