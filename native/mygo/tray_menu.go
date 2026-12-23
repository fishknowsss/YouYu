package main

import (
	"context"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

const trayRegionNodeLimit = 25

// Only the newest refresh can retain a full list during a burst. Compute the
// visible menu after coalescing, off the native window loop.
type trayRefresh struct {
	view  traySnapshotView
	nodes []biz.ProxyNode
}

type trayNodeView struct {
	Name             string
	Delay            int
	Active, Favorite bool
	strategy         bool
}

type traySnapshotView struct {
	revision                            uint64
	Status, Mode, Strategy, CurrentNode string
	CurrentDelay                        int
	FastestName                         string
	MenuBarDisplay                      string
	NetworkRegion, NetworkColo          string
	OpenAtLogin, TUN                    bool
	Ports                               struct{ MixedPort int }
	Traffic                             struct{ TodayUpload, TodayDownload int64 }
	Nodes                               []trayNodeView
}

type trayRegionGroup struct {
	Key   string
	Label string
}

var trayRegionOrder = []trayRegionGroup{
	{Key: "hk", Label: "香港"},
	{Key: "tw", Label: "台湾"},
	{Key: "jp", Label: "日本"},
	{Key: "sg", Label: "新加坡"},
	{Key: "us", Label: "美国"},
	{Key: "kr", Label: "韩国"},
	{Key: "eu", Label: "欧洲"},
	{Key: "other", Label: "其他"},
}

type nodeRegionInfo struct {
	Code       string
	GroupKey   string
	GroupLabel string
}

type regionMatcher struct {
	code       string
	groupKey   string
	groupLabel string
	pattern    *regexp.Regexp
}

// Scope (?i:...) to full names and unambiguous codes so 2-letter codes that collide
// with common English words (IT, IN, MY, ID, SE, AR, US, TH) stay case-sensitive.
var regionMatchers = []regionMatcher{
	{code: "HK", groupKey: "hk", groupLabel: "香港", pattern: regexp.MustCompile(`香港|深港|广港|廣港|沪港|滬港|京港|莞港|粤港|粵港|中港|🇭🇰|(?i:hong\s*kong|(?:^|[^a-z])(?:hk|hkg)(?:[^a-z]|$))`)},
	{code: "TW", groupKey: "tw", groupLabel: "台湾", pattern: regexp.MustCompile(`台湾|台灣|台北|臺北|高雄|深台|深臺|广台|廣臺|沪台|滬臺|厦台|廈臺|🇹🇼|(?i:taiwan|taipei|(?:^|[^a-z])(?:tw|twn)(?:[^a-z]|$))`)},
	{code: "JP", groupKey: "jp", groupLabel: "日本", pattern: regexp.MustCompile(`日本|东京|東京|大阪|名古屋|福冈|福岡|沪日|滬日|深日|广日|廣日|京日|苏日|蘇日|中日|🇯🇵|(?i:japan|tokyo|osaka|nagoya|fukuoka|(?:^|[^a-z])(?:jp|jpn)(?:[^a-z]|$))`)},
	{code: "SG", groupKey: "sg", groupLabel: "新加坡", pattern: regexp.MustCompile(`新加坡|狮城|獅城|深新|广新|廣新|沪新|滬新|京新|🇸🇬|(?i:singapore|(?:^|[^a-z])(?:sg|sgp)(?:[^a-z]|$))`)},
	{code: "US", groupKey: "us", groupLabel: "美国", pattern: regexp.MustCompile(`美国|美國|美西|美东|美東|深美|沪美|滬美|广美|廣美|京美|中美|洛杉矶|洛杉磯|圣何塞|聖何塞|西雅图|西雅圖|纽约|紐約|达拉斯|達拉斯|芝加哥|硅谷|🇺🇸|(?i:united\s*states|america|los\s*angeles|san\s*jose|seattle|silicon\s*valley|dallas|chicago|new\s*york|miami|phoenix|ashburn|(?:^|[^a-z])usa(?:[^a-z]|$))|(?:^|[^A-Za-z])(?:US(?:[^A-Za-z]|$)|us[-_\d])`)},
	{code: "KR", groupKey: "kr", groupLabel: "韩国", pattern: regexp.MustCompile(`韩国|韓國|首尔|首爾|沪韩|滬韓|深韩|深韓|广韩|廣韓|京韩|京韓|青韩|青韓|中韩|中韓|🇰🇷|(?i:korea|seoul|(?:^|[^a-z])(?:kr|kor)(?:[^a-z]|$))`)},
	{code: "UK", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`英国|英國|伦敦|倫敦|🇬🇧|(?i:united\s*kingdom|britain|london|(?:^|[^a-z])(?:uk|gb)(?:[^a-z]|$))`)},
	{code: "DE", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`德国|德國|法兰克福|法蘭克福|柏林|🇩🇪|(?i:germany|frankfurt|berlin|(?:^|[^a-z])de(?:[^a-z]|$))`)},
	{code: "FR", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`法国|法國|巴黎|🇫🇷|(?i:france|paris|(?:^|[^a-z])fr(?:[^a-z]|$))`)},
	{code: "NL", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`荷兰|荷蘭|阿姆斯特丹|🇳🇱|(?i:netherlands|amsterdam|(?:^|[^a-z])nl(?:[^a-z]|$))`)},
	{code: "CH", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`瑞士|苏黎世|🇨🇭|(?i:switzerland|zurich|(?:^|[^a-z])ch(?:[^a-z]|$))`)},
	{code: "SE", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`瑞典|斯德哥尔摩|🇸🇪|(?i:sweden|stockholm)|(?:^|[^A-Za-z])SE(?:[^A-Za-z]|$)`)},
	{code: "IT", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`意大利|米兰|🇮🇹|(?i:italy|milan)|(?:^|[^A-Za-z])IT(?:[^A-Za-z]|$)`)},
	{code: "ES", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`西班牙|马德里|🇪🇸|(?i:spain|madrid|(?:^|[^a-z])es(?:[^a-z]|$))`)},
	{code: "IE", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`爱尔兰|愛爾蘭|都柏林|🇮🇪|(?i:ireland|dublin|(?:^|[^a-z])ie(?:[^a-z]|$))`)},
	{code: "PL", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`波兰|波蘭|华沙|🇵🇱|(?i:poland|warsaw|(?:^|[^a-z])pl(?:[^a-z]|$))`)},
	{code: "EU", groupKey: "eu", groupLabel: "欧洲", pattern: regexp.MustCompile(`欧洲|歐洲|🇪🇺|(?i:europe|(?:^|[^a-z])eu(?:[^a-z]|$))`)},
	{code: "CA", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`加拿大|多伦多|多倫多|温哥华|溫哥華|🇨🇦|(?i:canada|toronto|vancouver|montreal|(?:^|[^a-z])ca(?:[^a-z]|$))`)},
	{code: "AU", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`澳大利亚|澳大利亞|澳洲|悉尼|墨尔本|🇦🇺|(?i:australia|sydney|melbourne|(?:^|[^a-z])au(?:[^a-z]|$))`)},
	{code: "IN", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`印度|孟买|🇮🇳|(?i:india|mumbai|bangalore)|(?:^|[^A-Za-z])IN(?:[^A-Za-z]|$)`)},
	{code: "RU", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`俄罗斯|俄羅斯|莫斯科|🇷🇺|(?i:russia|moscow|(?:^|[^a-z])ru(?:[^a-z]|$))`)},
	{code: "TR", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`土耳其|伊斯坦布尔|🇹🇷|(?i:turkey|istanbul|(?:^|[^a-z])tr(?:[^a-z]|$))`)},
	{code: "BR", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`巴西|圣保罗|🇧🇷|(?i:brazil|sao\s*paulo|(?:^|[^a-z])br(?:[^a-z]|$))`)},
	{code: "AR", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`阿根廷|🇦🇷|(?i:argentina)|(?:^|[^A-Za-z])AR(?:[^A-Za-z]|$)`)},
	{code: "MY", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`马来西亚|馬來西亞|吉隆坡|🇲🇾|(?i:malaysia|kuala\s*lumpur)|(?:^|[^A-Za-z])MY(?:[^A-Za-z]|$)`)},
	{code: "TH", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`泰国|泰國|曼谷|🇹🇭|(?i:thailand|bangkok)|(?:^|[^A-Za-z])TH(?:[^A-Za-z]|$)`)},
	{code: "VN", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`越南|河内|胡志明|🇻🇳|(?i:vietnam|(?:^|[^a-z])vn(?:[^a-z]|$))`)},
	{code: "PH", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`菲律宾|菲律賓|马尼拉|🇵🇭|(?i:philippines|manila|(?:^|[^a-z])ph(?:[^a-z]|$))`)},
	{code: "ID", groupKey: "other", groupLabel: "其他", pattern: regexp.MustCompile(`印尼|印度尼西亚|雅加达|🇮🇩|(?i:indonesia|jakarta)|(?:^|[^A-Za-z])ID(?:[^A-Za-z]|$)`)},
}

var coloRegionCodes = map[string]string{
	"HKG": "HK", "MFM": "HK",
	"TPE": "TW", "KHH": "TW",
	"NRT": "JP", "HND": "JP", "KIX": "JP", "OKA": "JP", "FUK": "JP",
	"SIN": "SG",
	"ICN": "KR",
	"LAX": "US", "SJC": "US", "SFO": "US", "SEA": "US", "DFW": "US", "ORD": "US",
	"EWR": "US", "JFK": "US", "IAD": "US", "MIA": "US", "ATL": "US", "PHX": "US",
	"DEN": "US", "LAS": "US", "BOS": "US", "PDX": "US",
	"LHR": "UK", "MAN": "UK", "EDI": "UK",
	"FRA": "DE", "DUS": "DE", "MUC": "DE", "HAM": "DE", "TXL": "DE", "BER": "DE",
	"CDG": "FR", "MRS": "FR", "LYS": "FR",
	"AMS": "NL",
	"ZRH": "CH", "GVA": "CH",
	"ARN": "SE", "GOT": "SE",
	"MXP": "IT", "FCO": "IT",
	"MAD": "ES", "BCN": "ES",
	"DUB": "IE",
	"WAW": "PL",
	"YYZ": "CA", "YVR": "CA", "YUL": "CA", "YYC": "CA",
	"SYD": "AU", "MEL": "AU", "BNE": "AU", "PER": "AU",
	"BOM": "IN", "DEL": "IN", "MAA": "IN", "BLR": "IN", "HYD": "IN",
	"KUL": "MY", "BKK": "TH", "CNX": "TH", "SGN": "VN", "HAN": "VN",
	"MNL": "PH", "CEB": "PH", "CGK": "ID",
	"IST": "TR", "GRU": "BR", "GIG": "BR", "EZE": "AR", "DME": "RU", "LED": "RU",
}

func extractNodeRegion(name string) nodeRegionInfo {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "未连接" || isTrayStrategyNode(trimmed) {
		return nodeRegionInfo{GroupKey: "other", GroupLabel: "其他"}
	}
	for _, m := range regionMatchers {
		if m.pattern.MatchString(trimmed) {
			return nodeRegionInfo{Code: m.code, GroupKey: m.groupKey, GroupLabel: m.groupLabel}
		}
	}
	return nodeRegionInfo{GroupKey: "other", GroupLabel: "其他"}
}

func extractRegionCode(name string) string {
	return extractNodeRegion(name).Code
}

func regionCodeFromNetwork(region, colo string) string {
	if r := strings.TrimSpace(region); r != "" {
		if len(r) == 2 && isASCIILetter(r[0]) && isASCIILetter(r[1]) {
			code := strings.ToUpper(r)
			if code == "GB" {
				return "UK"
			}
			return code
		}
		if code := extractRegionCode(r); code != "" {
			return code
		}
	}
	if c := strings.ToUpper(strings.TrimSpace(colo)); c != "" {
		return coloRegionCodes[c]
	}
	return ""
}

func isASCIILetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func resolveExitRegionCode(v traySnapshotView) string {
	if v.Status != "running" || v.Mode == "direct" {
		return ""
	}
	node := strings.TrimSpace(v.CurrentNode)
	if strings.EqualFold(node, "DIRECT") || strings.EqualFold(node, "REJECT") {
		return ""
	}
	if code := extractRegionCode(node); code != "" {
		return code
	}
	return regionCodeFromNetwork(v.NetworkRegion, v.NetworkColo)
}

const (
	menuBarFigureSpace = "\u2007"
	menuBarSpeedWidth  = 4
)

func padMenuBarSpeed(s string) string {
	if len(s) >= menuBarSpeedWidth {
		return s
	}
	return strings.Repeat(menuBarFigureSpace, menuBarSpeedWidth-len(s)) + s
}

func formatCompactSpeed(bps int64) string {
	if bps < 0 {
		bps = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case bps >= 999*mb+mb/2:
		g := float64(bps) / float64(gb)
		if g >= 9.95 {
			return padMenuBarSpeed(fmt.Sprintf("%.0fG", g))
		}
		return padMenuBarSpeed(fmt.Sprintf("%.1fG", g))
	case bps >= 999*kb+kb/2:
		m := float64(bps) / float64(mb)
		if m >= 9.95 {
			return padMenuBarSpeed(fmt.Sprintf("%.0fM", m))
		}
		return padMenuBarSpeed(fmt.Sprintf("%.1fM", m))
	case bps >= kb:
		return padMenuBarSpeed(fmt.Sprintf("%.0fK", float64(bps)/float64(kb)))
	default:
		return padMenuBarSpeed("0K")
	}
}

func formatMenuBarSpeed(up, down int64) string {
	if up < 0 {
		up = 0
	}
	if down < 0 {
		down = 0
	}
	const kb = 1024
	if down < kb && up >= kb {
		return "↑" + formatCompactSpeed(up)
	}
	return "↓" + formatCompactSpeed(down)
}

func formatMenuBarTitleForOS(goos string, v traySnapshotView, stats biz.RuntimeStats) string {
	if goos != "darwin" || v.Status != "running" {
		return ""
	}
	switch v.MenuBarDisplay {
	case "speed":
		return formatMenuBarSpeed(stats.UploadPerSecond, stats.DownloadPerSecond)
	case "region":
		return resolveExitRegionCode(v)
	default:
		return ""
	}
}

func formatMenuBarTitle(v traySnapshotView, stats biz.RuntimeStats) string {
	return formatMenuBarTitleForOS(runtime.GOOS, v, stats)
}

func formatProxyExportCommand(port int) string {
	if port < 1 || port > 65535 {
		return ""
	}
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("$env:HTTPS_PROXY = $env:HTTP_PROXY = 'http://127.0.0.1:%d'\r\n$env:ALL_PROXY = 'socks5://127.0.0.1:%d'", port, port)
	}
	return fmt.Sprintf("export https_proxy=http://127.0.0.1:%d http_proxy=http://127.0.0.1:%d all_proxy=socks5://127.0.0.1:%d", port, port, port)
}

func formatTrayBytes(bytes int64) string {
	if bytes < 0 {
		bytes = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case bytes >= gb:
		return fmt.Sprintf("%.1fGB", float64(bytes)/float64(gb))
	case bytes >= mb:
		return fmt.Sprintf("%.1fMB", float64(bytes)/float64(mb))
	case bytes >= kb:
		return fmt.Sprintf("%.0fKB", float64(bytes)/float64(kb))
	default:
		return fmt.Sprintf("%dB", bytes)
	}
}

func modeDisplayLabel(mode string) string {
	switch mode {
	case "global":
		return "全局"
	case "direct":
		return "直连"
	default:
		return "规则"
	}
}

func formatTrayStatusLine(v traySnapshotView) string {
	switch v.Status {
	case "running":
		if v.Mode == "direct" {
			return "已连接 · 直连模式"
		}
		node := strings.TrimSpace(v.CurrentNode)
		if node == "" || node == "未连接" {
			return fmt.Sprintf("已连接（%s）", modeDisplayLabel(v.Mode))
		}
		if d := v.CurrentDelay; d > 0 {
			return fmt.Sprintf("已连接 · %s · %d ms（%s）", node, d, modeDisplayLabel(v.Mode))
		}
		return fmt.Sprintf("已连接 · %s（%s）", node, modeDisplayLabel(v.Mode))
	case "failed":
		return "连接异常 · 待恢复"
	default:
		return "未连接"
	}
}

func formatTrayDetailLine(v traySnapshotView) string {
	if v.Traffic.TodayUpload > 0 || v.Traffic.TodayDownload > 0 {
		return fmt.Sprintf("今日流量  ↑ %s · ↓ %s", formatTrayBytes(v.Traffic.TodayUpload), formatTrayBytes(v.Traffic.TodayDownload))
	}

	return ""
}

func formatTrayTooltip(v traySnapshotView) string {
	if v.Status == "failed" || v.Mode == "direct" {
		return "YouYu · " + formatTrayStatusLine(v)
	}
	if v.Status == "running" {
		node := strings.TrimSpace(v.CurrentNode)
		if node != "" && node != "未连接" {
			if d := v.CurrentDelay; d > 0 {
				return fmt.Sprintf("YouYu · %s (%d ms)", node, d)
			}
			return "YouYu · " + node
		}
		return "YouYu · 已连接"
	}
	return "YouYu · 未连接"
}

func isTrayStrategyNode(name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed == "自动选择" || trimmed == "故障转移" || trimmed == "负载均衡" || trimmed == "DIRECT" || trimmed == "REJECT"
}

func (n trayNodeView) before(other trayNodeView) bool {
	return n.Delay > 0 && (other.Delay == 0 || n.Delay < other.Delay)
}

func insertOrderedTrayNode(list []trayNodeView, n trayNodeView, limit int) []trayNodeView {
	if limit > 0 && len(list) == limit {
		if !n.before(list[limit-1]) {
			return list
		}
		list = list[:limit-1]
	}
	pos := sort.Search(len(list), func(i int) bool { return n.before(list[i]) })
	return slices.Insert(list, pos, n)
}

// Retain all favorite nodes plus up to trayRegionNodeLimit servers per region,
// inserting after equal delays so ties and untested nodes keep subscription order.
func (r *trayRefresh) menuView() traySnapshotView {
	v := r.view
	type regionBucket struct {
		favorites []trayNodeView
		others    []trayNodeView
	}
	buckets := make(map[string]*regionBucket, len(trayRegionOrder))
	bucketFor := func(key string) *regionBucket {
		b := buckets[key]
		if b == nil {
			b = &regionBucket{}
			buckets[key] = b
		}
		return b
	}
	best, count := 0, 0
	var selected trayNodeView
	var selectedKey string
	for i := range r.nodes {
		raw := &r.nodes[i]
		if v.CurrentDelay == 0 && (raw.Active || raw.Name == v.CurrentNode) {
			v.CurrentDelay = raw.Delay
		}
		if isTrayStrategyNode(raw.Name) {
			continue
		}
		n := trayNodeView{Name: raw.Name, Delay: raw.Delay, Active: raw.Active, Favorite: raw.Favorite}
		key := extractNodeRegion(n.Name).GroupKey
		if n.Name == v.CurrentNode || (selected.Name == "" && n.Active) {
			selected = n
			selectedKey = key
		}
		if n.Delay > 0 {
			count++
			if best == 0 || n.Delay < best {
				best = n.Delay
				v.FastestName = n.Name
			}
		}
		b := bucketFor(key)
		if n.Favorite {
			b.favorites = insertOrderedTrayNode(b.favorites, n, 0)
		} else {
			b.others = insertOrderedTrayNode(b.others, n, trayRegionNodeLimit)
		}
	}
	if v.Strategy == "manual" && selected.Name != "" && !selected.Favorite {
		b := bucketFor(selectedKey)
		if !slices.Contains(b.others, selected) {
			if len(b.others) == trayRegionNodeLimit {
				b.others[len(b.others)-1] = selected
			} else {
				b.others = append(b.others, selected)
			}
		}
	}
	if count < 2 {
		v.FastestName = ""
	}
	total := 0
	for _, rg := range trayRegionOrder {
		if b := buckets[rg.Key]; b != nil {
			total += len(b.favorites) + len(b.others)
		}
	}
	v.Nodes = make([]trayNodeView, 0, total)
	for _, rg := range trayRegionOrder {
		b := buckets[rg.Key]
		if b == nil {
			continue
		}
		v.Nodes = append(v.Nodes, b.favorites...)
		v.Nodes = append(v.Nodes, b.others...)
	}
	return v
}

func buildProductTrayItems(d *Desktop, v traySnapshotView) []*mygo.MenuItem {
	return buildQuickMenu(d, v, false)
}

func trayModeItems(d *Desktop, mode string) []*mygo.MenuItem {
	if mode != "global" && mode != "direct" {
		mode = "rule"
	}
	var items []*mygo.MenuItem
	for _, value := range []string{"rule", "global", "direct"} {
		items = append(items, &mygo.MenuItem{Label: modeDisplayLabel(value), Type: mygo.MenuItemRadio, Checked: mode == value, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("setMode", value) }})
	}
	return items
}

func trayNodeItems(d *Desktop, v traySnapshotView) []*mygo.MenuItem {
	// Use the same automatic selection policy as Home. Strategy placeholders
	// are not servers and must not reappear as manual pinning options.
	var servers, favorites []trayNodeView
	grouped := make(map[string][]trayNodeView, len(trayRegionOrder))
	for _, n := range v.Nodes {
		if n.strategy || isTrayStrategyNode(n.Name) {
			continue
		}
		servers = append(servers, n)
		if n.Favorite {
			favorites = insertOrderedTrayNode(favorites, n, 0)
		}
		key := extractNodeRegion(n.Name).GroupKey
		grouped[key] = insertOrderedTrayNode(grouped[key], n, 0)
	}
	if len(servers) == 0 {
		return nil
	}
	items := []*mygo.MenuItem{
		{Label: "自动选择", Type: mygo.MenuItemRadio, Checked: v.Strategy != "manual", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("selectBestAutoNode") }},
		{Label: "全部测速", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("testAllNodes") }},
		mygo.Separator(),
	}
	buildItems := func(list []trayNodeView, showStar bool) ([]*mygo.MenuItem, bool) {
		out := make([]*mygo.MenuItem, 0, len(list))
		hasChecked := false
		for _, n := range list {
			label := n.Name
			if showStar && n.Favorite {
				label = "★ " + label
			}
			if n.Delay > 0 {
				label += fmt.Sprintf(" · %d ms", n.Delay)
			}
			if n.Name == v.FastestName {
				label += " · 最快"
			}
			name := n.Name
			checked := v.Strategy == "manual" && (n.Active || n.Name == v.CurrentNode)
			item := &mygo.MenuItem{
				Label:   label,
				Type:    mygo.MenuItemRadio,
				Checked: checked,
				Click:   func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("selectNode", name) },
			}
			if checked {
				hasChecked = true
				out = slices.Insert(out, 0, item)
			} else {
				out = append(out, item)
			}
		}
		return out, hasChecked
	}
	if len(favorites) > 0 {
		favItems, _ := buildItems(favorites, true)
		items = append(items, favItems...)
	}
	useRegionSubmenus := len(servers) > 8 && len(grouped) >= 2
	if !useRegionSubmenus {
		var rest []trayNodeView
		for _, n := range servers {
			if !n.Favorite {
				rest = insertOrderedTrayNode(rest, n, 0)
			}
		}
		if len(rest) == 0 {
			return items
		}
		if len(favorites) > 0 {
			items = append(items, mygo.Separator())
		}
		choices, _ := buildItems(rest, false)
		const quick = 8
		if len(choices) > quick {
			items = append(items, choices[:quick]...)
			return append(items, &mygo.MenuItem{Label: "更多节点", Submenu: choices[quick:]})
		}
		return append(items, choices...)
	}
	if len(favorites) > 0 {
		items = append(items, mygo.Separator())
	}
	for _, rg := range trayRegionOrder {
		list := grouped[rg.Key]
		if len(list) == 0 {
			continue
		}
		sub, hasChecked := buildItems(list, true)
		label := fmt.Sprintf("%s (%d)", rg.Label, len(sub))
		if hasChecked {
			label += " · 当前"
		}
		items = append(items, &mygo.MenuItem{Label: label, Submenu: sub})
	}
	return items
}

func buildQuickMenu(d *Desktop, v traySnapshotView, pet bool) []*mygo.MenuItem {
	running := v.Status == "running"
	status := formatTrayStatusLine(v)
	if running && v.TUN {
		status += " · TUN"
	}
	items := []*mygo.MenuItem{{Label: status, Disabled: true}}
	if !pet {
		if detail := formatTrayDetailLine(v); detail != "" {
			items = append(items, &mygo.MenuItem{ID: "usage", Label: detail, Disabled: true})
		}
	}
	label, op := "启动代理", "start"
	if running {
		label, op = "停止代理", "stop"
	} else if v.Status == "failed" {
		label, op = "重试恢复", "stop"
	}
	items = append(items, mygo.Separator(), &mygo.MenuItem{Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayOperation(op) }})
	if running && v.Mode != "direct" {
		if nodes := trayNodeItems(d, v); len(nodes) > 0 {
			items = append(items, &mygo.MenuItem{Label: "切换节点", Submenu: nodes})
		}
	}
	if !pet || running {
		items = append(items, &mygo.MenuItem{Label: "代理模式", Submenu: trayModeItems(d, v.Mode)})
	}
	if !pet {
		nextTUN := !v.TUN
		items = append(items, &mygo.MenuItem{
			ID:      "tun",
			Label:   "TUN 模式",
			Type:    mygo.MenuItemCheckbox,
			Checked: v.TUN,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go d.runTrayCall("saveSettings", map[string]any{"tunEnabled": nextTUN}, "advanced-save")
			},
		})
	}
	open := &mygo.MenuItem{Label: "打开 YouYu", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.showMain) }}
	hide := &mygo.MenuItem{Label: "隐藏桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.hidePetLocked(true) }) }}
	dock := &mygo.MenuItem{Label: "移到右下角", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.dockPetBottomRightLocked) }}
	if pet {
		return append(items, mygo.Separator(), open, dock, hide)
	}
	if running && v.Ports.MixedPort > 0 {
		items = append(items, &mygo.MenuItem{Label: fmt.Sprintf("复制终端代理命令 (:%d)", v.Ports.MixedPort), Click: func(*mygo.MenuItem, *mygo.Window) {
			mygo.Clipboard.WriteText(formatProxyExportCommand(v.Ports.MixedPort))
		}})
	}
	items = append(items, mygo.Separator(), open)
	if d.petVisible {
		items = append(items, hide, dock)
	} else {
		items = append(items, &mygo.MenuItem{Label: "显示桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.showPetLocked(true) }) }})
	}
	items = append(items, mygo.Separator(),
		&mygo.MenuItem{Label: "设置…", Click: func(*mygo.MenuItem, *mygo.Window) { d.openSettingsFromMenu() }},
		&mygo.MenuItem{ID: "login", Label: "登录时启动", Type: mygo.MenuItemCheckbox, Checked: v.OpenAtLogin, Click: func(item *mygo.MenuItem, _ *mygo.Window) { d.changeLoginItem(item.IsChecked()) }},
		&mygo.MenuItem{Label: "检查更新…", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCheckUpdate() }})
	if runtime.GOOS == "windows" {
		items = append(items, &mygo.MenuItem{Label: "网络修复…", Click: func(*mygo.MenuItem, *mygo.Window) { go d.repairFromTray() }})
	}
	return append(items, mygo.Separator(), &mygo.MenuItem{Label: "退出 YouYu", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }})
}

func (d *Desktop) repairFromTray() {
	if !core.repairDialog.CompareAndSwap(false, true) {
		return
	}
	defer core.repairDialog.Store(false)
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageInfo,
		Title:   "网络修复",
		Message: "选择修复方式",
		Detail:  "先尝试修复当前连接。重启会中断连接并重新打开 YouYu，系统隧道需要手动开启。",
		Buttons: []string{"修复", "重启应用", "取消"}, DefaultButton: 0, CancelButton: 2,
	})
	if err != nil || core.quitPending.Load() {
		return
	}
	switch answer.Button {
	case 0:
		d.runTrayOperation("repair")
	case 1:
		core.relaunch.Store(true)
		mygo.App.Quit()
	}
}

func trayUpdateFeedback(st desktopUpdateState) (openSettings bool, message string) {
	switch st.Status {
	case "available":
		return true, ""
	case "checking":
		return false, "正在检查更新，请稍候"
	case "downloading":
		if st.Percent > 0 {
			return false, fmt.Sprintf("正在下载更新（%.0f%%），请在设置页查看进度", st.Percent)
		}
		return false, "正在下载更新，请在设置页查看进度"
	case "installing":
		return false, "正在安装更新，请稍候"
	case "failed":
		if st.Message != "" {
			return false, st.Message
		}
		return false, "检查更新失败，请稍后重试"
	default:
		if st.Message != "" {
			return false, st.Message
		}
		return false, "已是最新版本"
	}
}

func (d *Desktop) runTrayCheckUpdate() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = manageUpdate(ctx, false)
	openSettings, msg := trayUpdateFeedback(updateState())
	if openSettings {
		d.openSettingsFromMenu()
		return
	}
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageInfo,
		Title:   "软件更新",
		Message: msg,
		Buttons: []string{"好"},
	})
}

func (d *Desktop) dockPetBottomRightLocked() {
	if d.pet == nil {
		d.showPetLocked(false)
	}
	if d.pet == nil {
		return
	}
	a := d.petDisplay.WorkArea
	pos := mygo.Rectangle{X: a.X + a.Width - 190, Y: a.Y + a.Height - 212, Width: 190, Height: 212}
	d.pet.SetPosition(pos.X, pos.Y)
	d.petBounds = pos
	d.setState("edgeRight")
	d.steps = nil
	d.drag = nil
	d.layoutNotice()
	d.savePosition()
}

func (d *Desktop) scheduleTrayRefresh() {
	if d.trayRefresh == nil {
		return
	}
	select {
	case d.trayRefresh <- struct{}{}:
	default:
	}
}

func (d *Desktop) trayRefreshWorker() {
	gate := d.trayRefresh
	var previous traySnapshotView
	for {
		select {
		case <-d.stop:
			return
		case <-gate:
			// Brief coalesce window to avoid rebuilding menu multiple times during bursts.
			select {
			case <-d.stop:
				return
			case <-time.After(120 * time.Millisecond):
			}
			select {
			case <-gate:
			default:
			}
			d.applyTraySnapshot(&previous)
		}
	}
}

// Compare only the fields that change menu structure or labels. Test progress
// and usage have their own updates and never invalidate node menu items.
func (v traySnapshotView) sameMenu(other traySnapshotView) bool {
	return v.Status == other.Status && v.TUN == other.TUN && v.Mode == other.Mode && v.Strategy == other.Strategy &&
		v.CurrentNode == other.CurrentNode && v.OpenAtLogin == other.OpenAtLogin && v.Ports == other.Ports &&
		v.CurrentDelay == other.CurrentDelay && v.FastestName == other.FastestName && slices.Equal(v.Nodes, other.Nodes)
}

func newTrayRefresh(snapshot biz.AppSnapshot) *trayRefresh {
	view := traySnapshotView{
		revision:       snapshot.NodesRevision,
		Status:         snapshot.Status,
		Mode:           snapshot.Mode,
		Strategy:       snapshot.Strategy,
		CurrentNode:    snapshot.CurrentNode,
		MenuBarDisplay: snapshot.Features.MenuBarDisplay,
		NetworkRegion:  snapshot.Network.Region,
		NetworkColo:    snapshot.Network.Colo,
	}
	view.TUN = snapshot.Features.TUNEnabled
	view.Traffic.TodayUpload = snapshot.Traffic.TodayUpload
	view.Traffic.TodayDownload = snapshot.Traffic.TodayDownload
	return &trayRefresh{view: view, nodes: snapshot.Nodes}
}

// Reuse only menu fields from an RPC already completed in this burst.
func (d *Desktop) rememberTraySnapshot(snapshot biz.AppSnapshot) {
	d.pendingTray.Store(newTrayRefresh(snapshot))
	d.scheduleTrayRefresh()
}

// This is private to the tray worker. Keep at most the visible menu, not
// a second full list. Mode, usage and ports can change independently.
func (r *trayRefresh) resolveMenu(previous traySnapshotView) traySnapshotView {
	v := r.view
	if v.revision == 0 || v.revision != previous.revision || v.CurrentNode != previous.CurrentNode || v.Strategy != previous.Strategy {
		return r.menuView()
	}
	v.Nodes, v.FastestName, v.CurrentDelay = previous.Nodes, previous.FastestName, previous.CurrentDelay
	return v
}

func (d *Desktop) applyTraySnapshot(previous *traySnapshotView) {
	if d.stopping.Load() || d.tray == nil {
		return
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return
	}
	pending := d.pendingTray.Swap(nil)
	if pending == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		snapshot, err := engine.ReadSnapshot(ctx)
		if err != nil {
			return
		}
		pending = newTrayRefresh(snapshot)
	}
	view := pending.resolveMenu(*previous)
	*previous = view
	view.Ports.MixedPort = engine.MixedPort()
	// Install in order on the desktop loop alongside the ten-second samples.
	_, _ = d.perform(context.Background(), func() (DesktopReply, error) {
		if !d.stopping.Load() {
			// Network activity never needs to query login items.
			view.OpenAtLogin = d.renderedTray.OpenAtLogin
			if d.renderedTray.sameMenu(view) {
				d.renderedTray.MenuBarDisplay = view.MenuBarDisplay
				d.renderedTray.NetworkRegion = view.NetworkRegion
				d.renderedTray.NetworkColo = view.NetworkColo
				d.syncTrayTUNCheckLocked(view.TUN)
				d.updateTrayUsage(view.Traffic.TodayUpload, view.Traffic.TodayDownload)
				d.syncTrayTitleLocked()
			} else {
				d.setTrayMenu(view)
			}
		}
		return DesktopReply{}, nil
	})
}

func backgroundRequest(args []string) bool {
	return runtime.GOOS == "windows" && (slices.Contains(args, "--hidden") || slices.Contains(args, "--startup"))
}

// Run only on activation or menu access, and once after an explicit change.
func (d *Desktop) refreshLoginItem() {
	if verifyWindow || d.stopping.Load() || d.changingLogin.Load() || d.menu == nil {
		return
	}
	enabled := mygo.App.OpenAtLogin()
	item := d.menu.ItemByID("login")
	if item == nil || (enabled == d.renderedTray.OpenAtLogin && enabled == item.IsChecked()) {
		return
	}
	d.renderedTray.OpenAtLogin = enabled
	item.SetChecked(enabled)
	if runtime.GOOS == "windows" {
		d.tray.SetMenu(d.menu)
	}
}

func (d *Desktop) changeLoginItem(wanted bool) {
	if !d.changingLogin.CompareAndSwap(false, true) {
		return
	}
	go func() {
		message := ""
		if !verifyWindow && !d.stopping.Load() {
			message = applyLoginItemChange(wanted, mygo.App.SetOpenAtLogin)
		}
		d.action(func() {
			d.changingLogin.Store(false)
			d.refreshLoginItem()
			if d.main != nil && d.mainReady {
				_ = SnapshotChanged.Emit(d.main, true)
			}
			if message != "" {
				go func() {
					_, _ = mygo.Dialog.Message(mygo.MessageOptions{
						Type: mygo.MessageWarning, Title: "登录时启动",
						Message: message, Buttons: []string{"好"},
					})
				}()
			}
		})
	}()
}

func (d *Desktop) updateTrayTitleLocked(title string) {
	if d.tray == nil || d.trayTitle == title {
		return
	}
	d.trayTitle = title
	d.tray.SetTitle(title)
}

func (d *Desktop) syncTrayTitleLocked() {
	stats := d.lastRuntime
	if d.renderedTray.Status != "running" {
		stats = biz.RuntimeStats{}
		d.lastRuntime = stats
	}
	d.updateTrayTitleLocked(formatMenuBarTitle(d.renderedTray, stats))
}

func (d *Desktop) syncTrayTUNCheckLocked(enabled bool) {
	if d.menu == nil {
		return
	}
	item := d.menu.ItemByID("tun")
	if item == nil || item.IsChecked() == enabled {
		return
	}
	item.SetChecked(enabled)
	if runtime.GOOS == "windows" && d.tray != nil {
		d.tray.SetMenu(d.menu)
	}
}

func (d *Desktop) syncTrayIconLocked(connected bool, force bool) {
	if d.tray == nil {
		return
	}
	wantState := uint8(1)
	if connected {
		wantState = 2
	}
	wantSize := windowsTrayIconTargetSize()
	if !force && d.trayIconState == wantState && d.trayIconSize == wantSize {
		return
	}
	icon, size := trayIconWithSize(connected)
	d.tray.SetIcon(icon, runtime.GOOS == "darwin")
	d.trayIconState = wantState
	d.trayIconSize = size
}

func (d *Desktop) setTrayMenu(view traySnapshotView) {
	d.renderedTray = view
	d.menu = mygo.NewMenu(buildProductTrayItems(d, view))
	d.tray.SetMenu(d.menu)
	d.syncTrayIconLocked(view.Status == "running", false)
	d.tray.SetToolTip(formatTrayTooltip(view))
	d.syncTrayTitleLocked()
}

func (d *Desktop) updateTrayUsage(up, down int64) {
	v := &d.renderedTray
	if d.menu == nil || v.Traffic.TodayUpload == up && v.Traffic.TodayDownload == down {
		return
	}
	before := formatTrayDetailLine(*v)
	v.Traffic.TodayUpload, v.Traffic.TodayDownload = up, down
	after := formatTrayDetailLine(*v)
	if before == after {
		return
	}
	item := d.menu.ItemByID("usage")
	if item == nil || after == "" {
		d.setTrayMenu(*v)
		return
	}
	item.SetLabel(after)
	// MyGo on Windows stores the closed tray's snapshot separately from
	// visible native menu items. Reuse the existing items for its next popup.
	if runtime.GOOS == "windows" {
		d.tray.SetMenu(d.menu)
	}
}

func (d *Desktop) runTrayCall(method string, args ...any) {
	_, err := service.call(context.Background(), method, args...)
	d.action(func() {
		if d.main != nil && d.mainReady {
			_ = SnapshotChanged.Emit(d.main, true)
		}
	})
	d.scheduleTrayRefresh()
	if err != nil {
		d.action(d.showMain)
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  d.mainWindow(),
			Type:    mygo.MessageWarning,
			Title:   "YouYu",
			Message: err.Error(),
			Buttons: []string{"好"},
		})
	}
}
