package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	DiagnosticLogCapacity       = 200
	DiagnosticSnapshotLogLimit  = 80
	DiagnosticLogMessageLimit   = 4096
	DiagnosticCoalesceWindow    = 2 * time.Minute
)

type diagnosticEntry struct {
	summaryMessage string
	exportMessage  string
	coalesceKey    string
	firstAt        time.Time
	lastAt         time.Time
	occurrences    int
}

type DiagnosticLogBuffer struct {
	mu       sync.Mutex
	capacity int
	entries  []diagnosticEntry
	dropped  int
}

func NewDiagnosticLogBuffer() *DiagnosticLogBuffer {
	return &DiagnosticLogBuffer{capacity: DiagnosticLogCapacity}
}

func (b *DiagnosticLogBuffer) Capacity() int { return b.capacity }

func (b *DiagnosticLogBuffer) Size() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.entries)
}

func (b *DiagnosticLogBuffer) DroppedCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dropped
}

func (b *DiagnosticLogBuffer) Append(input string) {
	b.AppendAt(input, time.Now())
}

func (b *DiagnosticLogBuffer) AppendAt(input string, at time.Time) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" || reClixml.MatchString(trimmed) {
		return
	}
	safe := toSafeDiagnosticLine(trimmed)
	if safe == "" {
		return
	}
	exportMsg := boundString(safe, DiagnosticLogMessageLimit)
	summaryMsg := exportMsg
	key := "message:" + exportMsg
	if target, network, ok := parseMihomoDialWarning(trimmed); ok {
		summaryMsg = boundString(toSafeDiagnosticLine(fmt.Sprintf("连接警告：%s 访问失败（%s）", target, network)), DiagnosticLogMessageLimit)
		key = mihomoCoalesceKey(safe)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	for i := len(b.entries) - 1; i >= 0; i-- {
		if b.entries[i].coalesceKey != key {
			continue
		}
		elapsed := at.Sub(b.entries[i].lastAt)
		if elapsed >= 0 && elapsed <= DiagnosticCoalesceWindow {
			entry := b.entries[i]
			entry.summaryMessage = summaryMsg
			entry.exportMessage = exportMsg
			entry.lastAt = at
			entry.occurrences++
			if i != len(b.entries)-1 {
				b.entries = append(b.entries[:i], b.entries[i+1:]...)
				b.entries = append(b.entries, entry)
			} else {
				b.entries[i] = entry
			}
			return
		}
		break
	}
	b.entries = append(b.entries, diagnosticEntry{
		summaryMessage: summaryMsg,
		exportMessage:  exportMsg,
		coalesceKey:    key,
		firstAt:        at,
		lastAt:         at,
		occurrences:    1,
	})
	if len(b.entries) > b.capacity {
		excess := len(b.entries) - b.capacity
		b.entries = append([]diagnosticEntry(nil), b.entries[excess:]...)
		b.dropped += excess
	}
}

func (b *DiagnosticLogBuffer) GetLogs(limit int) []string {
	return b.formatLogs(limit, false)
}

func (b *DiagnosticLogBuffer) GetExportLogs(limit int) []string {
	return b.formatLogs(limit, true)
}

func (b *DiagnosticLogBuffer) formatLogs(limit int, export bool) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if limit <= 0 || len(b.entries) == 0 {
		return []string{}
	}
	start := 0
	if len(b.entries) > limit {
		start = len(b.entries) - limit
	}
	out := make([]string, 0, len(b.entries)-start)
	for _, e := range b.entries[start:] {
		msg := e.summaryMessage
		if export {
			msg = e.exportMessage
		}
		if e.occurrences <= 1 {
			out = append(out, fmt.Sprintf("%s %s", e.lastAt.Format("2006-01-02 15:04:05"), msg))
		} else {
			out = append(out, fmt.Sprintf("%s - %s %s（重复 %d 次）",
				e.firstAt.Format("2006-01-02 15:04:05"),
				e.lastAt.Format("2006-01-02 15:04:05"),
				msg, e.occurrences))
		}
	}
	return out
}

var (
	reClixml        = regexp.MustCompile(`(?i)^\[mihomo\]\s*#<\s*CLIXML\s*$`)
	reURL           = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>|]+`)
	reTrailingPunct = regexp.MustCompile(`[).,;!?，。；！）]+$`)
	reUserPathMac   = regexp.MustCompile(`(?i)/Users/[^/\r\n\s"'<>|]+`)
	reUserPathWin   = regexp.MustCompile(`(?i)\b([A-Za-z]:[\\/]+Users[\\/]+)[^\\/\r\n\s"'<>|]+`)
	reBearer        = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/-]{8,}=*`)
	reBasic         = regexp.MustCompile(`(?i)\bBasic\s+[A-Za-z0-9+/_=-]{8,}`)
	reLineSensitive = regexp.MustCompile(`(?i)(["']?)((?:proxy[_ -]?)?authorization|(?:set[_ -]?)?cookies?|proxy[_ -]?(?:server(?:\(s\))?|override))(["']?)\s*([:=：])\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\[已隐藏\]|[^|\r\n}]+)`)
	reSensitiveKey  = regexp.MustCompile(`(?i)(["']?)((?:(?:controller|client|device|private|shared)[_ -]?)?secret|(?:(?:access|refresh|session|auth)[_ -]?)?token|credentials?|api[_ -]?key|(?:private|secret)[_ -]?key|passphrase|password|device[_ -]?(?:id|key|seed|name)|session[_ -]?id|user[_ -]?(?:id|name)|accounts?(?:[_ -]?(?:id|name|email))?|e[_ -]?mail|login(?:[_ -]?(?:id|name))?|(?:remote[_ -]?)?subscription[_ -]?url|x[_ -]?device[_ -]?signature|x[_ -]?youyu[_ -]?signature)(["']?)\s*([:=：])\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\[已隐藏\]|[^\s|,;}]+)`)
	reEmail         = regexp.MustCompile(`(?i)\b[A-Z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[A-Z0-9](?:[A-Z0-9-]{0,61}[A-Z0-9])?(?:\.[A-Z0-9](?:[A-Z0-9-]{0,61}[A-Z0-9])?)+\b`)
	reJWT           = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b`)
	reUUID          = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reLongHex       = regexp.MustCompile(`\b[A-Fa-f0-9]{32,}\b`)
	reLongToken     = regexp.MustCompile(`\b[A-Za-z0-9+/_=-]{40,}\b`)
	reMihomoTime    = regexp.MustCompile(`(?i)\btime\s*=\s*(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\S+)`)
	reMihomoWarnLvl = regexp.MustCompile(`(?i)level=(?:warning|error)`)
	reMihomoDial    = regexp.MustCompile(`(?i)\[(TCP|UDP)\]\s+dial`)
	reMihomoDest    = regexp.MustCompile(`-->\s+(\[[^\]]+\]|[^:\s]+)(?::\d+)?(?:\s|$)`)
)

func RedactDiagnosticText(input string) string {
	s := reURL.ReplaceAllStringFunc(input, redactURL)
	s = reUserPathMac.ReplaceAllString(s, "/Users/[已隐藏]")
	s = reUserPathWin.ReplaceAllString(s, "${1}[已隐藏]")
	s = reLineSensitive.ReplaceAllString(s, "${1}${2}${3}${4}[已隐藏]")
	s = reBearer.ReplaceAllString(s, "Bearer [已隐藏]")
	s = reBasic.ReplaceAllString(s, "Basic [已隐藏]")
	s = reSensitiveKey.ReplaceAllString(s, "${1}${2}${3}${4}[已隐藏]")
	s = reEmail.ReplaceAllString(s, "[已隐藏邮箱]")
	s = reJWT.ReplaceAllString(s, "[已隐藏标识]")
	s = reUUID.ReplaceAllString(s, "[已隐藏标识]")
	s = reLongHex.ReplaceAllString(s, "[已隐藏标识]")
	s = reLongToken.ReplaceAllString(s, "[已隐藏标识]")
	return s
}

func redactURL(raw string) string {
	trailing := reTrailingPunct.FindString(raw)
	candidate := strings.TrimSuffix(raw, trailing)
	u, err := url.Parse(candidate)
	if err != nil || u.Scheme == "" {
		return "[已隐藏网址]" + trailing
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "[已隐藏连接]" + trailing
	}
	hasPrivate := u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/")
	if hasPrivate {
		return fmt.Sprintf("%s://%s/[已隐藏]%s", scheme, u.Host, trailing)
	}
	return fmt.Sprintf("%s://%s%s", scheme, u.Host, trailing)
}

func toSafeDiagnosticLine(v string) string {
	s := RedactDiagnosticText(v)
	s = strings.ReplaceAll(s, "\r\n", " ↩ ")
	s = strings.ReplaceAll(s, "\n", " ↩ ")
	s = strings.ReplaceAll(s, "\r", " ↩ ")
	return strings.TrimSpace(s)
}

func boundString(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-1]) + "…"
}

func parseMihomoDialWarning(msg string) (string, string, bool) {
	if !strings.Contains(msg, "[mihomo]") || !reMihomoWarnLvl.MatchString(msg) {
		return "", "", false
	}
	m := reMihomoDial.FindStringSubmatch(msg)
	if len(m) < 2 {
		return "", "", false
	}
	network := strings.ToUpper(m[1])
	target := "外部站点"
	if dm := reMihomoDest.FindStringSubmatch(msg); len(dm) >= 2 && dm[1] != "" {
		target = strings.Trim(dm[1], "[]")
	}
	return target, network, true
}

func mihomoCoalesceKey(safe string) string {
	normalized := reMihomoTime.ReplaceAllString(safe, "time=[忽略]")
	sum := sha256.Sum256([]byte(normalized))
	return "mihomo:" + hex.EncodeToString(sum[:])
}

func ClassifyDiagnosticIssue(msg string) string {
	v := strings.ToLower(strings.TrimSpace(msg))
	if v == "" || strings.Contains(v, "aborterror") || strings.Contains(v, "已取消") || strings.Contains(v, "operation canceled") {
		return ""
	}
	switch {
	case containsAny(v, "access is denied", "access denied", "eacces", "eperm", "elevation", "administrator", "拒绝访问", "权限", "管理员", "授权"):
		return "permission"
	case containsAny(v, "system proxy", "系统代理", "代理设置", "网络服务"):
		return "system-proxy"
	case containsAny(v, "dns", "enotfound", "eai_again", "name resolution", "域名解析", "解析失败"):
		return "dns"
	case containsAny(v, "mihomo", "controller", "lifecycle", "kernel", "process exited", "eaddrinuse", "内核", "端口占用", "系统隧道"):
		return "kernel"
	case containsAny(v, "traffic identity", "signature", "activation", "重新登记", "登记", "身份验证", " 401"):
		return "registration"
	case containsAny(v, "timed out", "timeout", "econnrefused", "econnreset", "etimedout", "tls", "certificate", "connection", "连接失败", "网络异常"):
		return "network"
	case containsAny(v, "subscription", "rule provider", "ruleset", "yaml", "订阅", "规则集", "配置解析"):
		return "subscription"
	case containsAny(v, "traffic endpoint", "remote config", "后台", "远程配置"):
		return "backend"
	default:
		return "unknown"
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

type DiagnosticReportInput struct {
	ExportedAt      time.Time
	AppVersion      string
	BuildChannel    string
	Status          string
	Platform        string
	Architecture    string
	OSRelease       string
	Features        FeatureSettings
	Ports           RuntimePorts
	LastError       string
	Logs            []string
	LogCapacity     int
	DroppedLogCount int
}

func BuildDiagnosticReport(in DiagnosticReportInput) string {
	fmtBool := func(b bool) string {
		if b {
			return "开启"
		}
		return "关闭"
	}
	lines := []string{
		"YouYu 诊断日志",
		"导出时间: " + in.ExportedAt.UTC().Format(time.RFC3339Nano),
		"版本: " + toSafeDiagnosticLine(in.AppVersion),
		"通道: " + toSafeDiagnosticLine(in.BuildChannel),
		"状态: " + toSafeDiagnosticLine(in.Status),
		fmt.Sprintf("系统: %s %s %s", toSafeDiagnosticLine(in.Platform), toSafeDiagnosticLine(in.Architecture), toSafeDiagnosticLine(in.OSRelease)),
		fmt.Sprintf("日志条数: %d", len(in.Logs)),
		fmt.Sprintf("日志容量: %d 条", in.LogCapacity),
		fmt.Sprintf("已丢弃较早日志: %d 条", in.DroppedLogCount),
		"系统代理: " + fmtBool(in.Features.SystemProxyEnabled),
		"DNS 增强: " + fmtBool(in.Features.DNSEnhanced),
		"流量识别: " + fmtBool(in.Features.SnifferEnabled),
		"TUN: " + fmtBool(in.Features.TUNEnabled),
		fmt.Sprintf("运行端口: mixed=%d, controller=%d, dns=%d", in.Ports.MixedPort, in.Ports.ControllerPort, in.Ports.DNSPort),
		"",
	}
	lastErr := "无"
	if strings.TrimSpace(in.LastError) != "" {
		lastErr = toSafeDiagnosticLine(in.LastError)
	}
	lines = append(lines, "最近错误: "+lastErr, "", "日志:")
	if len(in.Logs) == 0 {
		lines = append(lines, "（无）")
	} else {
		for i, l := range in.Logs {
			lines = append(lines, fmt.Sprintf("[%03d] %s", i+1, toSafeDiagnosticLine(l)))
		}
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}
