package biz

import (
	"regexp"
	"strings"
	"sync"
	"time"
)

const kernelLogBufferCapacity = 400

var reMihomoLogLevel = regexp.MustCompile(`(?i)\blevel=(debug|info|warning|warn|error|fatal|silent)\b`)
var reMihomoMsgField = regexp.MustCompile(`msg="(?:\\.|[^"\\])*"`)

type KernelLogBuffer struct {
	mu       sync.Mutex
	capacity int
	nextSeq  uint64
	level    string
	entries  []KernelLogEntry
}

func NewKernelLogBuffer() *KernelLogBuffer {
	return &KernelLogBuffer{
		capacity: kernelLogBufferCapacity,
		level:    "warning",
		entries:  make([]KernelLogEntry, 0, 64),
	}
}

func normalizeKernelLogLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return "debug"
	case "info":
		return "info"
	default:
		return "warning"
	}
}

func (b *KernelLogBuffer) Level() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.level
}

func (b *KernelLogBuffer) SetLevel(level string) string {
	norm := normalizeKernelLogLevel(level)
	b.mu.Lock()
	b.level = norm
	b.mu.Unlock()
	return norm
}

func parseKernelLogLevel(line string) string {
	if m := reMihomoLogLevel.FindStringSubmatch(line); len(m) == 2 {
		lvl := strings.ToLower(m[1])
		if lvl == "warn" {
			return "warning"
		}
		return lvl
	}
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "error") || strings.Contains(lower, "失败") || strings.Contains(lower, "异常"):
		return "error"
	case strings.Contains(lower, "warning") || strings.Contains(lower, "warn") || strings.Contains(lower, "警告"):
		return "warning"
	default:
		return "info"
	}
}

func formatKernelLogMessage(raw string) string {
	safe := toSafeDiagnosticLine(raw)
	if safe == "" {
		return ""
	}
	safe = strings.TrimPrefix(safe, "[mihomo] ")
	if m := reMihomoMsgField.FindString(safe); len(m) >= 6 {
		unquoted := m[5 : len(m)-1]
		unquoted = strings.ReplaceAll(unquoted, `\"`, `"`)
		unquoted = strings.ReplaceAll(unquoted, `\\`, `\`)
		if trimmed := strings.TrimSpace(unquoted); trimmed != "" {
			return boundString(trimmed, DiagnosticLogMessageLimit)
		}
	}
	return boundString(safe, DiagnosticLogMessageLimit)
}

func (b *KernelLogBuffer) Append(raw string) {
	b.AppendAt(raw, time.Now())
}

func (b *KernelLogBuffer) AppendAt(raw string, at time.Time) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || reClixml.MatchString(trimmed) {
		return
	}
	msg := formatKernelLogMessage(trimmed)
	if msg == "" {
		return
	}
	lvl := parseKernelLogLevel(trimmed)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextSeq++
	entry := KernelLogEntry{
		Seq:     b.nextSeq,
		At:      at.Format("15:04:05"),
		Level:   lvl,
		Message: msg,
	}
	if len(b.entries) >= b.capacity {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = entry
	} else {
		b.entries = append(b.entries, entry)
	}
}

func (b *KernelLogBuffer) Snapshot(afterSeq uint64) KernelLogsSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]KernelLogEntry, 0, len(b.entries))
	for _, entry := range b.entries {
		if entry.Seq > afterSeq {
			out = append(out, entry)
		}
	}
	return KernelLogsSnapshot{
		Level:   b.level,
		Entries: out,
	}
}
