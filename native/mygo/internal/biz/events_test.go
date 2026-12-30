package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJournalRotationAndRedaction(t *testing.T) {
	dir := t.TempDir()
	j := newEventJournal(dir)
	j.record(RuntimeEvent{Category: "测试", Stage: "重试", Message: "private.person@example.test https://example.test/secret-route?secret=private-value", Error: "token=secret-value dial tcp 1.2.3.4:80"})
	j.close()
	again := newEventJournal(dir)
	defer again.close()
	events := again.list()
	if len(events) != 1 || containsAny(events[0].Message+events[0].Error, "private.person", "secret-route", "private-value", "secret-value", "1.2.3.4") {
		t.Fatal("not persisted safely", events)
	}
	files, _ := os.ReadDir(filepath.Join(dir, "events"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	dir = t.TempDir()
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 34; i++ {
		filename := fmt.Sprintf("events-20261211-%019d.jsonl", i)
		if i == 0 {
			filename = "events-20261204-0000000000000000099.jsonl"
		}
		f, err := os.Create(filepath.Join(dir, filename))
		if err != nil {
			t.Fatal(err)
		}
		if err = f.Truncate(eventFileLimit); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	paths := pruneEvents(dir, now, eventFileLimit)
	if len(paths) != 29 || !strings.HasSuffix(paths[0], "33.jsonl") {
		t.Fatal(paths)
	}
	if _, err := os.Stat(filepath.Join(dir, "unrelated.txt")); err != nil {
		t.Fatal(err)
	}
	if keep := pruneEvents(dir, now.Add(7*24*time.Hour), 0); len(keep) != 0 {
		t.Fatal(keep)
	}
}
func TestDiagnosticSessionOwnership(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	defer s.Close()
	ctx := context.Background()
	if _, err := s.changeLogLevel(ctx, "debug"); err != nil {
		t.Fatal(err)
	}
	s.ReleaseWindowDiagnostics()
	if s.kernelLogs.Level() != "warning" {
		t.Fatal("detail mode escaped window")
	}
	until, err := s.captureDiagnostics(ctx, true)
	if err != nil || until <= time.Now().UnixMilli() {
		t.Fatal(until, err)
	}
	s.ReleaseWindowDiagnostics()
	if s.kernelLogs.Level() != "debug" {
		t.Fatal("explicit recording canceled on close")
	}
	result, err := s.Execute(ctx, "exportDiagnostics", nil)
	if err != nil || !strings.Contains(result.(DiagnosticExportPayload).Text, "深度记录结束") || s.recording.until.Load() != 0 || s.kernelLogs.Level() != "warning" {
		t.Fatal("failed to release deep capture", err)
	}
	s.recording.mu.Lock()
	s.recording.until.Store(until)
	s.scheduleLogResetLocked(time.Millisecond)
	s.recording.mu.Unlock()
	for end := time.Now().Add(time.Second); time.Now().Before(end) && s.recording.until.Load() != 0; {
		time.Sleep(time.Millisecond)
	}
	if s.recording.until.Load() != 0 {
		t.Fatal("lease did not expire")
	}
}

func TestTransitionPreferences(t *testing.T) {
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	st, err := store.Read()
	if err != nil || st.CloseConnectionsOnNodeSwitch || !st.AutoFailover || st.AIExit != "auto" {
		t.Fatal("new defaults", err)
	}
	st.AutoFailover = false
	st.CloseConnectionsOnNodeSwitch = true
	st.AIExit, st.AINode = "fixed", "手选"
	st.AutoRegion = "jp"
	st.AutoFavoritesOnly = true
	if err = store.save(st); err != nil {
		t.Fatal(err)
	}
	saved, err := NewSettingsStore(dir).Read()
	if err != nil || saved.FeatureSettings != st.FeatureSettings {
		t.Fatal("lost preferences", err)
	}
}
func TestStreamDiagnosticSummary(t *testing.T) {
	summary := streamSummary([]ActiveConnection{
		{Network: "tcp", Host: "private.ChatGPT.com.", Upload: 1, Download: 3},
		{Network: "TCP", Process: "Codex.exe", Upload: 4},
		{Network: "tcp", Host: "api.openai.com"},
		{Network: "tcp", Host: "notopenai.com", Upload: 100},
		{Network: "tcp", Host: "chatgpt.com.example", Download: 1},
		{Network: "udp", Host: "openai.com", Upload: 1, Download: 1},
	})
	if strings.Contains(summary, "private") || !strings.Contains(summary, "双向有数据 1  仅发出 1  其他 1") {
		t.Fatal(summary)
	}
	var failures upstreamErrors
	for _, line := range []string{
		"--> chatgpt.com:443 error: TLS handshake timeout",
		"--> api.openai.com:443 error: deadline exceeded",
		"--> CHATGPT.COM:443 error: read: connection reset by peer",
		"--> other.example:443 error: openai.com timeout",
	} {
		failures.observe(line)
	}
	if failures != (upstreamErrors{1, 1, 1}) {
		t.Fatal(failures)
	}
}

func TestConnectionDiagnosticExport(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	defer s.Close()
	line := `[mihomo] level=warning msg="[TCP] dial 东京 01 (match DomainSuffix/unit.example) 127.0.0.1:62101 --> files.unit.example:443 error: dial tcp 192.0.2.1:443 timeout token=test-credential"`
	s.kernelLogs.Append(line)
	s.logs.Append(line)
	for _, deep := range []bool{false, true} {
		if deep {
			if _, err := s.captureDiagnostics(t.Context(), true); err != nil {
				t.Fatal(err)
			}
		}
		arg, err := ParseWindowRequest("exportDiagnostics", json.RawMessage(`["connections"]`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ParseWindowRequest("exportDiagnostics", json.RawMessage(`["raw"]`)); err == nil {
			t.Fatal("invalid mode accepted")
		}
		raw, err := s.Execute(t.Context(), "exportDiagnostics", arg)
		if err != nil {
			t.Fatal(err)
		}
		text := raw.(DiagnosticExportPayload).Text
		for _, term := range []string{"东京 01", "DomainSuffix/unit.example", "files.unit.example:443", "192.0.2.1:443", "timeout"} {
			if !strings.Contains(text, term) {
				t.Fatalf("missing %q in %s", term, text)
			}
		}
		if strings.Contains(text, "test-credential") {
			t.Fatal("credential in report")
		}
	}
}

func TestKernelIdentifiersStayOutOfJournalAndReports(t *testing.T) {
	dir := t.TempDir()
	s := isolatedService(t, dir)
	for _, line := range []string{
		`[TCP] dial private-node 127.0.0.1:10123 --> private.unit.example:443 error: timeout`,
		`[mihomo] level=debug msg="[DNS] resolve private.unit.example A from 127.0.0.1"`,
		`[mihomo] level=info msg="[TCP] 127.0.0.1:10122 --> private.unit.example:443 match DomainSuffix(private.unit.example) using A\"PrivateSelector[private-node]"`,
		`[mihomo] level=warning msg="[TCP] dial private-node (match DomainSuffix/private.unit.example) 127.0.0.1:2020 --> private.unit.example:443 error: dial tcp 127.0.0.1:44: timeout"`,
		`[mihomo] level=info msg="Start initial compatible provider private group"`,
		`[mihomo] level=error msg="initial proxy provider private account error: connection refused"`,
		`[mihomo] level=warning msg="[Provider] private provider pull error: context deadline exceeded"`,
		`[mihomo] level=info msg="[TCP] 127.0.0.1:3123(private app, uid=128771) --> printer:443 match DomainKeyword(privateKeyword) using PrivateSelector[private-node]"`,
		`[mihomo] level=info msg="[UDP] 127.0.0.1:3123(privateApp) --> printer:53 match ProcessPath(C:\private folder\app) using PrivateSelector"`,
		`[mihomo] level=debug msg="[DNS] resolve privatePrinter A from 192.168.17.9"`,
		`[mihomo] level=debug msg="[DNS] cache hit privateIntranet --> 192.168.17.9, expire at 2026-12-25 00:00:00"`,
	} {
		s.logs.Append(line)
		s.kernelLogs.Append(line)
	}
	check := func(text string) {
		t.Helper()
		if containsAny(strings.ToLower(text), "private", "128771", "printer", "192.168.17.9") {
			t.Fatal("exposed kernel identity", text)
		}
		if !strings.Contains(text, "context deadline exceeded") || !strings.Contains(text, "connection refused") {
			t.Fatal("lost provider error context", text)
		}
	}
	for _, deep := range []bool{false, true} {
		if deep {
			if _, err := s.captureDiagnostics(t.Context(), true); err != nil {
				t.Fatal(err)
			}
		}
		raw, err := s.Execute(t.Context(), "exportDiagnostics", nil)
		if err != nil {
			t.Fatal(err)
		}
		check(raw.(DiagnosticExportPayload).Text)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "events"))
	if err != nil || len(files) == 0 {
		t.Fatal("missing event journal", err)
	}
	var disk bytes.Buffer
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(dir, "events", f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		disk.Write(raw)
	}
	check(disk.String())
}

type gatedLaunch struct {
	PlatformAdapter
	started, release chan struct{}
}

func (g *gatedLaunch) StartChildProcess(cmd *exec.Cmd) (func(), error) {
	close(g.started)
	<-g.release
	return g.PlatformAdapter.StartChildProcess(cmd)
}
func TestLogLeaseReleasedWhileStarting(t *testing.T) {
	s, _ := realCore(t)
	st := defaultSettings()
	st.RuleProfile = "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveSubscriptionProfile(t.Context(), SubscriptionProfileInput{Kind: "yaml", Name: "local", YamlContent: "proxies: [{name: orig, type: direct}]", Activate: true}); err != nil {
		t.Fatal(err)
	}
	gate := &gatedLaunch{s.mihomo.platform, make(chan struct{}), make(chan struct{})}
	s.mihomo.platform = gate
	if _, err := s.changeLogLevel(t.Context(), "debug"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := s.Dispatch(t.Context(), "start", []byte("[]")); done <- err }()
	select {
	case <-gate.started:
	case <-time.After(2 * time.Second):
		t.Fatal("startup not reached")
	}
	closed := make(chan struct{})
	go func() { s.ReleaseWindowDiagnostics(); close(closed) }()
	close(gate.release)
	<-closed
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var config map[string]json.RawMessage
	if err := s.mihomo.ctrlRequest(t.Context(), "GET", "/configs", nil, &config); err != nil {
		t.Fatal(err)
	}
	if s.kernelLogs.Level() != "warning" || string(config["log-level"]) != `"warning"` || s.recording.timer != nil {
		t.Fatal("inconsistent log level after startup", s.kernelLogs.Level(), string(config["log-level"]))
	}
}
