package biz

import (
	"fmt"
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
	s := cloudTestService(t, dir, "")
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
