package biz

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiagnosticBufferOrder(t *testing.T) {
	b := NewDiagnosticLogBuffer()
	start := time.Now()
	// Exceed capacity and coalesce a warning across the wrap boundary.
	for i := 0; i < b.Capacity()+9; i++ {
		b.AppendAt(fmt.Sprintf("本地记录 %d", i), start)
	}
	b.AppendAt("本地记录 9", start.Add(time.Second))
	lines, count, dropped := b.snapshot(7, false)
	if count != 200 || dropped != 9 || len(lines) != 7 || !strings.HasSuffix(lines[0], "本地记录 203") || !strings.HasSuffix(lines[6], "本地记录 9（重复 2 次）") {
		t.Fatal(count, dropped, lines)
	}
	b.AppendAt("本地记录 9", start.Add(3*time.Minute))
	all, _, _ := b.snapshot(b.Capacity(), true)
	if len(all) != 200 || !strings.HasSuffix(all[0], "本地记录 11") || !strings.HasSuffix(all[198], "本地记录 9（重复 2 次）") || !strings.HasSuffix(all[199], "本地记录 9") {
		t.Fatal("unexpected log order")
	}
	b.AppendAt("本地记录 9", start.Add(3*time.Minute+time.Second))
	if recent := b.GetLogs(1); !strings.HasSuffix(recent[0], "本地记录 9（重复 2 次）") {
		t.Fatal(recent)
	}
}

func TestDiagnosticBoundaries(t *testing.T) {
	huge := strings.Repeat("x", 512<<10) + "YouYu listeners ready\r\n"
	sc := coreLogScanner(strings.NewReader(huge + "next\n" + huge + "last"))
	for _, want := range []string{"next", "last"} {
		if !sc.Scan() || sc.Text() != want {
			t.Fatalf("lost %s after oversized input: %v", want, sc.Err())
		}
	}
	if sc.Scan() || sc.Err() != nil {
		t.Fatal("oversized fragment escaped")
	}
	if boundString("中文🙂", 3) != "中文🙂" || boundString("中文🙂字", 3) != "中文…" {
		t.Fatal("invalid rune boundary")
	}
	buf := NewDiagnosticLogBuffer()
	buf.Append("[mihomo] level=warning [TCP] dial DIRECT --> member@example.invalid:443 error: failed")
	buf.Append("bAsIc abcde1234 /Users/exampleLogin/tmp accessToken：opaqueValue https://demo.invalid/privateLink")
	lines, _, _ := buf.snapshot(7, false)
	exported, _, _ := buf.snapshot(7, true)
	for _, text := range []string{strings.Join(lines, " "), strings.Join(exported, " ")} {
		if containsAny(text, "member@", "abcde1234", "exampleLogin", "opaqueValue", "privateLink") {
			t.Fatal("unredacted output")
		}
	}
}

func TestDiagnosticExportAfterSettingsFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, settingsFileName)
	const corrupt = "{invalid settings: privateText"
	if err := os.WriteFile(path, []byte(corrupt), 0600); err != nil {
		t.Fatal(err)
	}
	s := isolatedService(t, dir)
	if _, err := s.ReadSnapshot(t.Context()); err == nil {
		t.Fatal("expected a failed startup snapshot")
	}
	s.logs.Append("本地服务")
	raw, err := s.Execute(t.Context(), "exportDiagnostics", nil)
	if err != nil {
		t.Fatal(err)
	}
	report := raw.(DiagnosticExportPayload)
	if report.Count == 0 || !strings.Contains(report.Text, "本地服务") || !strings.Contains(report.Text, "无法读取网络设置") || containsAny(report.Text, "privateText", "TUN: 关闭") {
		t.Fatal("incorrect diagnostic export")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != corrupt {
		t.Fatal("damaged file changed")
	}
}

func BenchmarkDiagnosticBurst(b *testing.B) {
	entries := make([]string, 512)
	for i := range entries {
		entries[i] = fmt.Sprintf(`[mihomo] time="2026-12-16T01:02:03.456Z" level=warning msg="[TCP] dial DIRECT (match Match/) 127.0.0.1:41968 --> host%d.example.invalid:443 error: connect: connection refused"`, i)
	}
	for _, op := range []string{"append", "snapshot"} {
		b.Run(op, func(b *testing.B) {
			logs := NewDiagnosticLogBuffer()
			for i := range logs.Capacity() {
				logs.Append(entries[i])
			}
			next := logs.Capacity()
			b.ReportAllocs()
			for b.Loop() {
				if op == "snapshot" {
					_ = logs.GetLogs(DiagnosticSnapshotLogLimit)
				} else {
					logs.Append(entries[next%len(entries)])
					next++
				}
			}
		})
	}
}

func withTestHomeDir(t *testing.T, home string) {
	t.Helper()
	_ = currentHomeRedactor() // ensure sync.Once has already executed
	cachedHomeMu.Lock()
	prev := cachedHomeRedactor
	cachedHomeRedactor = compileHomePathRedactor(home)
	cachedHomeMu.Unlock()
	t.Cleanup(func() {
		cachedHomeMu.Lock()
		cachedHomeRedactor = prev
		cachedHomeMu.Unlock()
	})
}

func TestDiagnosticsSpaceUsernameAndExportTargetIPRedaction(t *testing.T) {
	// 1. Spaced and Unicode home directories are hidden without eating trailing error text or breaking classification.
	cases := []struct {
		home     string
		input    string
		leaks    []string
		preserve string
		wantKind string
	}{
		{
			home:     "/Users/John Doe",
			input:    `open /Users/John Doe/Library/Application Support/YouYu/settings.json: permission denied`,
			leaks:    []string{"John", "Doe"},
			preserve: "permission denied",
			wantKind: "permission",
		},
		{
			home:     "/Users/Alice Smith",
			input:    `/Users/Alice Smith timeout`,
			leaks:    []string{"Alice", "Smith"},
			preserve: "timeout",
			wantKind: "network",
		},
		{
			home:     `C:\Users\John Doe`,
			input:    `C:\Users\John Doe\AppData\Local\YouYu permission denied`,
			leaks:    []string{"John", "Doe"},
			preserve: "permission denied",
			wantKind: "permission",
		},
		{
			home:     "/Users/张 三",
			input:    `open /Users/张 三/Library/YouYu/config.yaml: connection timed out`,
			leaks:    []string{"张", "三"},
			preserve: "timed out",
			wantKind: "network",
		},
	}
	for _, tc := range cases {
		t.Run(tc.home, func(t *testing.T) {
			withTestHomeDir(t, tc.home)
			out := RedactDiagnosticText(tc.input)
			for _, leak := range tc.leaks {
				if strings.Contains(out, leak) {
					t.Fatalf("username token %q leaked: in=%q out=%q", leak, tc.input, out)
				}
			}
			if !strings.Contains(out, tc.preserve) {
				t.Fatalf("redaction ate trailing error text %q: out=%q", tc.preserve, out)
			}
			if got := ClassifyDiagnosticIssue(out); got != tc.wantKind {
				t.Fatalf("ClassifyDiagnosticIssue(%q) = %q, want %q", out, got, tc.wantKind)
			}
		})
	}

	// Quoted paths with spaces are also redacted without matching currentHome, and unquoted unrelated errors keep classification.
	for _, s := range []string{`failed to open "/Users/John Mary Doe"`, `open "C:\Users\Alice Bob\AppData"`} {
		out := RedactDiagnosticText(s)
		if containsAny(out, "John", "Mary", "Doe", "Alice", "Bob") {
			t.Fatalf("quoted spaced username leaked: in=%q out=%q", s, out)
		}
	}
	unmatched := RedactDiagnosticText(`/Users/Other User timeout`)
	if !strings.Contains(unmatched, "timeout") || ClassifyDiagnosticIssue(unmatched) != "network" {
		t.Fatalf("unmatched path ate trailing error text: %q", unmatched)
	}

	// 2. Exported diagnostic report redacts dial targets, mixed-case (Match ...), and real public proxy IPs while keeping local info readable.
	withTestHomeDir(t, `C:\Users\John Doe`)
	buf := NewDiagnosticLogBuffer()
	buf.Append(`[mihomo] time="2026-12-22T01:02:03Z" level=warning msg="[TCP] dial 节点选择[JP-01] (Match DomainSuffix/secret.corp.example) 127.0.0.1:51234 --> api.secret-target.example:443 error: dial tcp 45.67.89.10:443: i/o timeout"`)
	buf.Append(`[mihomo] level=warning msg="[UDP] dial 节点选择[HK-02] 127.0.0.1:53000 --> [2606:4700:4700::1111]:443 error: write udp 192.168.1.5:55555->103.21.244.10:443: network is unreachable"`)
	buf.Append(`dial tcp: lookup private-relay.airport.example: no such host (fallback 203.0.113.55)`)

	exportedLogs, _, _ := buf.snapshot(10, true)
	report := BuildDiagnosticReport(DiagnosticReportInput{
		ExportedAt:      time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		AppVersion:      "2.1.1",
		BuildChannel:    "standard",
		Status:          "running",
		Platform:        "darwin",
		Architecture:    "arm64",
		OSRelease:       "24.0.0",
		Ports:           RuntimePorts{MixedPort: 7890, ControllerPort: 9090, DNSPort: 1053},
		LastError:       "dial tcp 198.51.100.77:443: connection refused at C:\\Users\\John Doe\\AppData\\Local\\YouYu",
		Logs:            exportedLogs,
		LogCapacity:     200,
		DroppedLogCount: 0,
	})
	for _, secret := range []string{
		"api.secret-target.example",
		"secret.corp.example",
		"45.67.89.10",
		"2606:4700:4700::1111",
		"103.21.244.10",
		"private-relay.airport.example",
		"203.0.113.55",
		"198.51.100.77",
		"John",
		"Doe",
	} {
		if strings.Contains(report, secret) {
			t.Fatalf("exported diagnostics leaked %q:\n%s", secret, report)
		}
	}
	if !strings.Contains(report, "2026-12-22") || !strings.Contains(report, "版本: 2.1.1") || !strings.Contains(report, "mixed=7890") {
		t.Fatalf("exported diagnostics corrupted non-sensitive metadata:\n%s", report)
	}
}

type routeFixture struct{ PlatformAdapter }

func (routeFixture) routeForTarget(netip.Addr, string) string { return "测试路由" }

func TestAnonymizedDialStages(t *testing.T) {
	var buf strings.Builder
	entries := []KernelLogEntry{
		{Message: "[AnyTLS] new tls failed ms=22"}, {Message: "[AnyTLS] reused idle session"},
		{Message: "example error: failed to create session: dial tcp [2001:db8::1]:12345: timeout"},
		{Message: "example error: failed to create session: dial tcp [2001:db8::1]:12345: timeout"},
	}
	writeDialDiagnostics(&buf, entries, routeFixture{}, "private")
	text := buf.String()
	if !strings.Contains(text, "TLS 1") || !strings.Contains(text, "复用次数 1") || !strings.Contains(text, "IPv6  其他端口  2 次") || containsAny(text, "2001:", "private", "12345") {
		t.Fatal(text)
	}
}

func TestSessionTimeoutExport(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	st := defaultSettings()
	st.Strategy, st.SelectedNode = "manual", "private-node"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	for _, detail := range []string{
		"failed to create session: dial tcp 192.0.2.11:6767: i/o timeout",
		"failed to create session: context deadline exceeded",
		"failed to create session: connection refused",
		"dial tcp 192.0.2.15:443: i/o timeout",
	} {
		s.kernelLogs.Append("[TCP] dial private-node --> private.example:443 error: " + detail)
	}
	raw, err := s.Execute(t.Context(), "exportDiagnostics", nil)
	if err != nil {
		t.Fatal(err)
	}
	text := raw.(DiagnosticExportPayload).Text
	if !strings.Contains(text, "选点策略: 手动") || !strings.Contains(text, "代理新会话超时 2 条，其中连接节点 TCP 超时 1 条") || containsAny(text, "private", "192.0.2.") {
		t.Fatal(text)
	}
}

func TestDeepDialSummaryExcludesEarlierFailures(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	s.kernelLogs.Append("[AnyTLS] new tls failed ms=123")
	if _, err := s.captureDiagnostics(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	s.kernelLogs.Append("[AnyTLS] reused session")
	report := s.diagnosticDetails(t.Context(), nil, false)
	if !strings.Contains(report, "TLS 0") || !strings.Contains(report, "复用次数 1") {
		t.Fatal("dial summary included an earlier failure or missed reuse", report)
	}
}
