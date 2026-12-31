package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	DiagnosticLogCapacity      = 200
	DiagnosticSnapshotLogLimit = 7 // last seven rows on Home, exports use the full buffer
	DiagnosticLogMessageLimit  = 4096
	DiagnosticCoalesceWindow   = 2 * time.Minute
)

type diagnosticEntry struct {
	summaryMessage   string
	formattedSummary string
	exportMessage    string
	coalesceKey      string
	firstAt          time.Time
	lastAt           time.Time
	occurrences      int
}

type DiagnosticLogBuffer struct {
	journal  *eventJournal
	mu       sync.Mutex
	capacity int
	entries  []*diagnosticEntry
	dropped  int
}

func NewDiagnosticLogBuffer() *DiagnosticLogBuffer {
	return &DiagnosticLogBuffer{capacity: DiagnosticLogCapacity}
}

func (b *DiagnosticLogBuffer) Capacity() int { return b.capacity }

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
	// Only extract destinations from text that has already been redacted.
	summaryMsg := exportMsg
	var key string
	if target, network, ok := parseMihomoDialWarning(safe); ok {
		summaryMsg = boundString("连接警告："+target+" 访问失败（"+network+"）", DiagnosticLogMessageLimit)
		key = mihomoCoalesceKey(safe)
	} else {
		key = "message:" + exportMsg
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
			entry.formattedSummary = ""
			entry.exportMessage = exportMsg
			entry.lastAt = at
			entry.occurrences++
			b.moveToEnd(i)
			return
		}
		break
	}
	if b.journal != nil {
		b.journal.record(RuntimeEvent{At: at.UTC().Format(time.RFC3339Nano), Level: parseKernelLogLevel(exportMsg), Category: eventCategory(exportMsg), Stage: "运行", Message: exportMsg})
	}
	var entry *diagnosticEntry
	if len(b.entries) == b.capacity {
		entry = b.entries[0]
		b.moveToEnd(0)
		b.dropped++
	} else {
		entry = new(diagnosticEntry)
		b.entries = append(b.entries, entry)
	}
	*entry = diagnosticEntry{
		summaryMessage: summaryMsg, exportMessage: exportMsg, coalesceKey: key,
		firstAt: at, lastAt: at, occurrences: 1,
	}
}

// Keep the buffer in display order. Move references only, and reuse the
// oldest entry when full instead of allocating a new slice for each warning.
func (b *DiagnosticLogBuffer) moveToEnd(i int) {
	entry := b.entries[i]
	copy(b.entries[i:], b.entries[i+1:])
	b.entries[len(b.entries)-1] = entry
}

func (b *DiagnosticLogBuffer) snapshot(limit int, export bool) (lines []string, count, dropped int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.formatLocked(limit, export, false), len(b.entries), b.dropped
}

func (b *DiagnosticLogBuffer) GetLogs(limit int) []string {
	logs, _, _ := b.snapshot(limit, false)
	return logs
}

func (b *DiagnosticLogBuffer) report(includeConnections bool) ([]string, int, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.formatLocked(b.capacity, true, includeConnections), len(b.entries), b.dropped
}

func (b *DiagnosticLogBuffer) formatLocked(limit int, export, includeConnections bool) []string {
	if limit <= 0 || len(b.entries) == 0 {
		return []string{}
	}
	start := 0
	if len(b.entries) > limit {
		start = len(b.entries) - limit
	}
	out := make([]string, 0, len(b.entries)-start)
	for _, e := range b.entries[start:] {
		if export {
			message := e.exportMessage
			if !includeConnections {
				message = redactExportDiagnosticText(message)
			}
			out = append(out, e.format(message))
			continue
		}
		if e.formattedSummary == "" {
			e.formattedSummary = e.format(e.summaryMessage)
		}
		out = append(out, e.formattedSummary)
	}
	return out
}

func (e *diagnosticEntry) format(msg string) string {
	const layout = "2006-01-02 15:04:05"
	if e.occurrences <= 1 {
		return e.lastAt.Format(layout) + " " + msg
	}
	return fmt.Sprintf("%s - %s %s（重复 %d 次）", e.firstAt.Format(layout), e.lastAt.Format(layout), msg, e.occurrences)
}

var (
	reClixml            = regexp.MustCompile(`(?i)^\[mihomo\]\s*#<\s*CLIXML\s*$`)
	reURL               = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>|]+`)
	reTrailingPunct     = regexp.MustCompile(`[).,;!?，。；！）]+$`)
	reUserPathMacQuoted = regexp.MustCompile(`(?i)(["'])/Users/[^/\r\n"'<>|]+([/"'])`)
	reUserPathMac       = regexp.MustCompile(`(?i)/Users/[^/\r\n\s"'<>|]+`)
	reUserPathWinQuoted = regexp.MustCompile(`(?i)(["'])([A-Za-z]:[\\/]+Users[\\/]+)[^\\/\r\n"'<>|]+([\\/"'])`)
	reUserPathWin       = regexp.MustCompile(`(?i)\b([A-Za-z]:[\\/]+Users[\\/]+)[^\\/\r\n\s"'<>|]+`)
	reBearer            = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/-]{8,}=*`)
	reBasic             = regexp.MustCompile(`(?i)\bBasic\s+[A-Za-z0-9+/_=-]{8,}`)
	reLineSensitive     = regexp.MustCompile(`(?i)(["']?)((?:proxy[_ -]?)?authorization|(?:set[_ -]?)?cookies?|proxy[_ -]?(?:server(?:\(s\))?|override))(["']?)\s*([:=：])\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\[已隐藏\]|[^|\r\n}]+)`)
	reSensitiveKey      = regexp.MustCompile(`(?i)(["']?)((?:(?:controller|client|device|private|shared)[_ -]?)?secret|(?:(?:access|refresh|session|auth)[_ -]?)?token|credentials?|api[_ -]?key|(?:private|secret)[_ -]?key|passphrase|password|device[_ -]?(?:id|key|seed|name)|session[_ -]?id|user[_ -]?(?:id|name)|accounts?(?:[_ -]?(?:id|name|email))?|e[_ -]?mail|login(?:[_ -]?(?:id|name))?|(?:remote[_ -]?)?subscription[_ -]?url|x[_ -]?device[_ -]?signature|x[_ -]?youyu[_ -]?signature)(["']?)\s*([:=：])\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\[已隐藏\]|[^\s|,;}]+)`)
	reEmail             = regexp.MustCompile(`(?i)\b[A-Z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[A-Z0-9](?:[A-Z0-9-]{0,61}[A-Z0-9])?(?:\.[A-Z0-9](?:[A-Z0-9-]{0,61}[A-Z0-9])?)+\b`)
	reJWT               = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b`)
	reUUID              = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reLongHex           = regexp.MustCompile(`\b[A-Fa-f0-9]{32,}\b`)
	reLongToken         = regexp.MustCompile(`\b[A-Za-z0-9+/_=-]{40,}\b`)
	reMihomoTime        = regexp.MustCompile(`(?i)\btime\s*=\s*(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\S+)`)
	reMihomoWarnLvl     = regexp.MustCompile(`(?i)level=(?:warning|error)`)
	reMihomoDial        = regexp.MustCompile(`(?i)\[(TCP|UDP)\]\s+dial`)
	reMihomoDest        = regexp.MustCompile(`-->\s+(\[[^\]]+\]|[^:\s]+)(?::\d+)?(?:\s|$)`)
	reExportHost        = regexp.MustCompile(`(?i)\b(?:[a-z0-9_-]+\.)+[a-z][a-z0-9-]{1,62}\b`)
	reExportSelector    = regexp.MustCompile(`(?i)(\busing\s+)[^\r\n]+|\bdial\s+[^"\r\n]*?\s+\(match\s+`)
	reExportSource      = regexp.MustCompile(`(?i)(\[(?:tcp|udp)\]\s+(?:dial\s+)?)[^\r\n]*?(\s+-->|"?$)`)
	reExportRuleInfo    = regexp.MustCompile(`(?i)(\bmatch\s+[a-z0-9_-]+\()[^\r\n]*?(\)\s+using\s+|"?$)`)
	reExportProvider    = regexp.MustCompile(`(?i)(\b(?:start initial(?: compatible)?|(?:initial|parse) (?:proxy|rule)) provider\s+|\[provider\]\s+)[^\r\n]*?( (?:pull |read bundle file )?error:|'s content | not updated | extract successful |"?$)`)
	reExportDNS         = regexp.MustCompile(`(?i)(\[dns\]\s+(?:resolve |cache hit |hijack |system dns update |truncated reply )?)[^\r\n]*?( error:|"?$)`)
	reExportMihomoArrow = regexp.MustCompile(`(-->\s*)(?:\[[^\]]+\]|[^\s"'()]+)(?::\d+)?`)
	reExportMatchRule   = regexp.MustCompile(`(?i)(\(match\s+(?:Domain(?:Suffix|Keyword|Wildcard|Regex)?|IPCIDR6?)/)[^)\s]+(\))`)
	reExportNetIO       = regexp.MustCompile(`(?i)\b((?:read|write)\s+(?:tcp|udp)[46]?\s+)(?:\[[^\]]+\]|[^\s:]+):\d+->(?:\[[^\]]+\]|[^\s:]+):\d+`)
	reExportNetDial     = regexp.MustCompile(`(?i)\b(dial\s+(?:tcp|udp|ip)[46]?\s+)(?:\[[^\]]+\]|[^\s:]+):\d+(?:->(?:\[[^\]]+\]|[^\s:]+):\d+)?`)
	reExportLookup      = regexp.MustCompile(`(?i)\b(lookup\s+)([^\s:]+)(:)`)
	reIPv4Candidate     = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reIPv6Candidate     = regexp.MustCompile(`(?i)\[?[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7}(?::\d{1,3}(?:\.\d{1,3}){3})?\]?`)
	reHomeUsersMac      = regexp.MustCompile(`(?i)^/Users/([^/]+)$`)
	reHomeUsersWin      = regexp.MustCompile(`(?i)^[A-Za-z]:[\\/]+Users[\\/]+([^\\/]+)$`)

	cachedHomeOnce     sync.Once
	cachedHomeMu       sync.RWMutex
	cachedHomeRedactor *homePathRedactor
)

type homePathRedactor struct {
	macRe  *regexp.Regexp
	winRe  *regexp.Regexp
	fullRe *regexp.Regexp
}

func compileHomePathRedactor(home string) *homePathRedactor {
	trimmed := strings.TrimRight(strings.TrimSpace(home), "/\\")
	if trimmed == "" {
		return nil
	}
	r := &homePathRedactor{}
	const boundary = `([\\/\s"'<>|:;,)\]]|$)`
	if m := reHomeUsersMac.FindStringSubmatch(trimmed); len(m) == 2 && m[1] != "" {
		r.macRe = regexp.MustCompile(`(?i)(/Users/)` + regexp.QuoteMeta(m[1]) + boundary)
	} else if m := reHomeUsersWin.FindStringSubmatch(trimmed); len(m) == 2 && m[1] != "" {
		r.winRe = regexp.MustCompile(`(?i)\b([A-Za-z]:[\\/]+Users[\\/]+)` + regexp.QuoteMeta(m[1]) + boundary)
	} else if len(trimmed) > 1 {
		parts := strings.FieldsFunc(trimmed, func(ch rune) bool { return ch == '/' || ch == '\\' })
		if len(parts) > 0 {
			escaped := make([]string, len(parts))
			for i, p := range parts {
				escaped[i] = regexp.QuoteMeta(p)
			}
			prefix := ""
			if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "\\") {
				prefix = `[\\/]+`
			}
			r.fullRe = regexp.MustCompile(`(?i)` + prefix + strings.Join(escaped, `[\\/]+`) + boundary)
		}
	}
	if r.macRe == nil && r.winRe == nil && r.fullRe == nil {
		return nil
	}
	return r
}

func currentHomeRedactor() *homePathRedactor {
	cachedHomeOnce.Do(func() {
		if home, err := os.UserHomeDir(); err == nil {
			cachedHomeMu.Lock()
			if cachedHomeRedactor == nil {
				cachedHomeRedactor = compileHomePathRedactor(home)
			}
			cachedHomeMu.Unlock()
		}
	})
	cachedHomeMu.RLock()
	r := cachedHomeRedactor
	cachedHomeMu.RUnlock()
	return r
}

func RedactDiagnosticText(input string) string {
	// Skip only patterns missing a required literal or minimum byte length.
	// Preserve the replacement order, including nested URLs and credentials.
	s := input
	if strings.Contains(s, "://") {
		s = reURL.ReplaceAllStringFunc(s, redactURL)
	}
	if strings.ContainsAny(s, "/\\") {
		if hr := currentHomeRedactor(); hr != nil {
			if hr.macRe != nil {
				s = hr.macRe.ReplaceAllString(s, "${1}[已隐藏]${2}")
			}
			if hr.winRe != nil {
				s = hr.winRe.ReplaceAllString(s, "${1}[已隐藏]${2}")
			}
			if hr.fullRe != nil {
				s = hr.fullRe.ReplaceAllString(s, "[已隐藏主目录]${1}")
			}
		}
	}
	if strings.Contains(s, "/") {
		s = reUserPathMacQuoted.ReplaceAllString(s, "${1}/Users/[已隐藏]${2}")
		s = reUserPathMac.ReplaceAllString(s, "/Users/[已隐藏]")
	}
	if strings.ContainsAny(s, "/\\") {
		s = reUserPathWinQuoted.ReplaceAllString(s, "${1}${2}[已隐藏]${3}")
		s = reUserPathWin.ReplaceAllString(s, "${1}[已隐藏]")
	}
	keys := strings.ContainsAny(s, ":=：")
	if keys {
		s = reLineSensitive.ReplaceAllString(s, "${1}${2}${3}${4}[已隐藏]")
	}
	if strings.ContainsAny(s, "Bb") {
		s = reBearer.ReplaceAllString(s, "Bearer [已隐藏]")
		s = reBasic.ReplaceAllString(s, "Basic [已隐藏]")
	}
	if keys {
		s = reSensitiveKey.ReplaceAllString(s, "${1}${2}${3}${4}[已隐藏]")
	}
	if strings.Contains(s, "@") {
		s = reEmail.ReplaceAllString(s, "[已隐藏邮箱]")
	}
	if strings.Contains(s, "eyJ") {
		s = reJWT.ReplaceAllString(s, "[已隐藏标识]")
	}
	if len(s) >= 36 && strings.Contains(s, "-") {
		s = reUUID.ReplaceAllString(s, "[已隐藏标识]")
	}
	if len(s) >= 32 {
		s = reLongHex.ReplaceAllString(s, "[已隐藏标识]")
	}
	if len(s) >= 40 {
		s = reLongToken.ReplaceAllString(s, "[已隐藏标识]")
	}
	return s
}

func redactExportDiagnosticText(input string) string {
	s := RedactDiagnosticText(input)
	if strings.Contains(s, ".") {
		s = reExportHost.ReplaceAllString(s, "[已隐藏域名]")
	}
	lower := strings.ToLower(s)
	// Kernel fields may contain bare hostnames, process names, UIDs and
	// arbitrary subscription labels that are not recognizable as addresses.
	if strings.Contains(lower, "[tcp]") || strings.Contains(lower, "[udp]") {
		s = reExportSource.ReplaceAllString(s, "${1}[已隐藏来源]${2}")
		s = reExportRuleInfo.ReplaceAllString(s, "${1}[已隐藏规则]${2}")
	}
	if strings.Contains(lower, "provider") {
		s = reExportProvider.ReplaceAllString(s, "${1}[已隐藏名称]${2}")
	}
	if strings.Contains(lower, "[dns]") {
		s = reExportDNS.ReplaceAllString(s, "${1}[已隐藏查询]${2}")
	}
	if strings.Contains(lower, "using ") || strings.Contains(lower, "(match ") {
		s = reExportSelector.ReplaceAllStringFunc(s, func(v string) string {
			if strings.HasPrefix(strings.ToLower(v), "dial ") {
				return "dial [已隐藏节点] (match "
			}
			return "using [已隐藏线路]"
		})
	}
	if strings.Contains(s, "-->") {
		s = reExportMihomoArrow.ReplaceAllString(s, "${1}[已隐藏目标]")
	}
	if strings.Contains(lower, "(match ") {
		s = reExportMatchRule.ReplaceAllString(s, "${1}[已隐藏规则]${2}")
		lower = strings.ToLower(s)
	}
	if strings.Contains(s, "->") {
		s = reExportNetIO.ReplaceAllString(s, "${1}[已隐藏连接]")
		lower = strings.ToLower(s)
	}
	if strings.Contains(lower, "dial ") {
		s = reExportNetDial.ReplaceAllString(s, "${1}[已隐藏目标]")
		lower = strings.ToLower(s)
	}
	if strings.Contains(lower, "lookup ") {
		s = reExportLookup.ReplaceAllString(s, "${1}[已隐藏目标]${3}")
	}
	if strings.Contains(s, ".") {
		s = reIPv4Candidate.ReplaceAllStringFunc(s, func(tok string) string {
			if addr, err := netip.ParseAddr(tok); err == nil && !isNonPublicAddr(addr) {
				return "[已隐藏IP]"
			}
			return tok
		})
	}
	if strings.Contains(s, ":") {
		s = reIPv6Candidate.ReplaceAllStringFunc(s, func(tok string) string {
			bare := strings.TrimPrefix(strings.TrimSuffix(tok, "]"), "[")
			if addr, err := netip.ParseAddr(bare); err == nil && addr.Is6() && !isNonPublicAddr(addr) {
				return "[已隐藏IP]"
			}
			return tok
		})
	}
	return s
}

func toSafeExportDiagnosticLine(v string) string {
	s := redactExportDiagnosticText(v)
	s = strings.ReplaceAll(s, "\r\n", " ↩ ")
	s = strings.ReplaceAll(s, "\n", " ↩ ")
	s = strings.ReplaceAll(s, "\r", " ↩ ")
	return strings.TrimSpace(s)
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
	if len(s) > maxRunes {
		n, cut := 0, 0
		for i := range s {
			if n == maxRunes {
				return s[:cut] + "…"
			}
			if n == maxRunes-1 {
				cut = i
			}
			n++
		}
	}
	return s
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
	case strings.Contains(v, "订阅") || strings.Contains(v, "规则集"):
		return "subscription"
	case containsAny(v, "access is denied", "access denied", "permission denied", "eacces", "eperm", "elevation", "administrator", "拒绝访问", "权限", "管理员", "授权"):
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
	IncludeConnections bool
	ExportedAt         time.Time
	AppVersion         string
	BuildChannel       string
	Status             string
	Platform           string
	Architecture       string
	OSRelease          string
	Features           *FeatureSettings
	Mode, Strategy     string
	Ports              RuntimePorts
	LastError          string
	Logs               []string
	LogCapacity        int
	DroppedLogCount    int
}

func BuildDiagnosticReport(in DiagnosticReportInput) string {
	safeLine := toSafeExportDiagnosticLine
	if in.IncludeConnections {
		safeLine = toSafeDiagnosticLine
	}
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
	}
	if in.Features == nil {
		lines = append(lines, "无法读取网络设置")
	} else {
		lines = append(lines,
			"模式: "+toSafeDiagnosticLine(in.Mode)+"  选点策略: "+StrategyLabels[in.Strategy],
			"自动故障切换: "+fmtBool(in.Features.AutoFailover)+"  仅收藏: "+fmtBool(in.Features.AutoFavoritesOnly),
			"系统代理: "+fmtBool(in.Features.SystemProxyEnabled),
			"广告拦截: "+fmtBool(in.Features.AdBlockEnabled),
			"DNS 增强: "+fmtBool(in.Features.DNSEnhanced),
			"流量识别: "+fmtBool(in.Features.SnifferEnabled),
			"TUN: "+fmtBool(in.Features.TUNEnabled))
	}
	lines = append(lines, fmt.Sprintf("运行端口: mixed=%d, controller=%d, dns=%d", in.Ports.MixedPort, in.Ports.ControllerPort, in.Ports.DNSPort), "")
	lastErr := "无"
	if strings.TrimSpace(in.LastError) != "" {
		lastErr = safeLine(in.LastError)
	}
	lines = append(lines, "最近操作错误: "+lastErr, "", "日志:")
	if len(in.Logs) == 0 {
		lines = append(lines, "（无）")
	} else {
		for i, l := range in.Logs {
			lines = append(lines, fmt.Sprintf("[%03d] %s", i+1, safeLine(l)))
		}
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}
