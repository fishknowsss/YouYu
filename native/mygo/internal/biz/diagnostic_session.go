package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type diagnosticSession struct {
	mu         sync.Mutex
	until      atomic.Int64
	startSeq   atomic.Uint64
	timer      *time.Timer
	generation uint64
}

func (s *Service) scheduleLogResetLocked(d time.Duration) {
	r := &s.recording
	if r.timer != nil {
		r.timer.Stop()
	}
	r.generation++
	generation := r.generation
	r.timer = time.AfterFunc(d, func() {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
		r.mu.Lock()
		defer r.mu.Unlock()
		if generation != r.generation || s.closing.Load() {
			return
		}
		r.until.Store(0)
		_, _ = s.setLogLevelLocked(context.Background(), "warning")
		s.notifyDesktop()
	})
}

func (s *Service) setLogLevelLocked(parent context.Context, level string) (string, error) {
	r := &s.recording
	r.generation++
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	level = normalizeKernelLogLevel(level)
	err := s.mihomo.SetLogLevel(ctx, level)
	if err != nil {
		// A lost PATCH reply can still mean the controller accepted it.
		r.until.Store(0)
		level = "warning"
		s.scheduleLogResetLocked(2 * time.Second)
	} else if level != "warning" {
		s.scheduleLogResetLocked(5 * time.Minute)
	}
	s.mihomo.mu.Lock()
	s.mihomo.logLevel = level
	s.mihomo.mu.Unlock()
	return s.kernelLogs.SetLevel(level), err
}

func (s *Service) changeLogLevel(ctx context.Context, level string) (string, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	r := &s.recording
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.closing.Load() || r.until.Load() > time.Now().UnixMilli() {
		return s.kernelLogs.Level(), nil
	}
	return s.setLogLevelLocked(ctx, level)
}

func (s *Service) captureDiagnostics(ctx context.Context, enable bool) (int64, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	r := &s.recording
	r.mu.Lock()
	defer r.mu.Unlock()
	r.until.Store(0)
	level := "warning"
	if enable {
		s.kernelLogs.mu.Lock()
		r.startSeq.Store(s.kernelLogs.nextSeq)
		s.kernelLogs.mu.Unlock()
		level = "debug"
	}
	if _, err := s.setLogLevelLocked(ctx, level); err != nil {
		return 0, err
	}
	if enable {
		r.until.Store(time.Now().Add(5 * time.Minute).UnixMilli())
	}
	s.notifyDesktop()
	return r.until.Load(), nil
}

func (s *Service) ReleaseWindowDiagnostics() {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	r := &s.recording
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.until.Load() == 0 && s.kernelLogs.Level() != "warning" && !s.closing.Load() {
		_, _ = s.setLogLevelLocked(context.Background(), "warning")
	}
}

func (s *Service) endDiagnosticSession() {
	r := &s.recording
	r.mu.Lock()
	defer r.mu.Unlock()
	r.generation++
	if r.timer != nil {
		r.timer.Stop()
	}
	r.until.Store(0)
}

func openAIHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "openai.com" || strings.HasSuffix(host, ".openai.com") ||
		host == "chatgpt.com" || strings.HasSuffix(host, ".chatgpt.com")
}

func streamSummary(rows []ActiveConnection) string {
	var duplex, waiting, other int
	for _, row := range rows {
		proc := strings.ToLower(filepath.Base(row.Process))
		if !strings.EqualFold(row.Network, "tcp") || (!openAIHost(row.Host) && proc != "codex" && proc != "codex.exe") {
			continue
		}
		switch {
		case row.Upload > 0 && row.Download > 0:
			duplex++
		case row.Upload > 0:
			waiting++
		default:
			other++
		}
	}
	if duplex+waiting+other == 0 {
		return "当前未观察到 Codex 或 OpenAI 的 TCP 连接。若正重连，请核对应用设置的代理端口。\r\n"
	}
	return fmt.Sprintf("Codex 或 OpenAI 活动 TCP 连接  双向有数据 %d  仅发出 %d  其他 %d（无法据此确认握手或请求成功）\r\n", duplex, waiting, other)
}

type upstreamErrors struct{ tls, timeout, reset int }

func (e *upstreamErrors) observe(line string) {
	_, tail, ok := strings.Cut(line, "--> ")
	if !ok {
		return
	}
	addr, detail, ok := strings.Cut(tail, " error: ")
	if !ok {
		return
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !openAIHost(host) {
		return
	}
	detail = strings.ToLower(detail)
	switch {
	case strings.Contains(detail, "tls:"), strings.Contains(detail, "tls handshake"), strings.Contains(detail, "x509:"):
		e.tls++
	case strings.Contains(detail, "timeout"), strings.Contains(detail, "deadline exceeded"):
		e.timeout++
	case strings.Contains(detail, "connection reset"), strings.Contains(detail, "forcibly closed"):
		e.reset++
	}
}

func (s *Service) diagnosticDetails(ctx context.Context, st *FeatureSettings, includeConnections bool) string {
	var buf strings.Builder
	var meta struct {
		Version string `json:"version"`
	}
	data, _ := os.ReadFile(filepath.Join(s.opts.ResourcesDir, "Mihomo-source.json"))
	if json.Unmarshal(data, &meta) == nil {
		fmt.Fprintf(&buf, "内核版本 %s\r\n", meta.Version)
	}
	if st != nil {
		fmt.Fprintf(&buf, "IPv6 %t  系统 DNS 回退 %t  广告拦截 %t  局域网 %t  AI %s\r\n", st.IPv6Enabled, st.DNSSystemFallback, st.AdBlockEnabled, st.AllowLan, st.AIExit)
	}
	if st != nil && st.TUNEnabled && s.isRunning() && s.platform.PlatformName() == "win32" {
		bound := s.mihomo.LoadedInterface()
		uplink, err := s.mihomo.readPhysicalUplink(ctx)
		switch {
		case err != nil || bound == "" || uplink == "":
			buf.WriteString("无法核对 TUN 出口网卡\r\n")
		case bound != uplink:
			buf.WriteString("TUN 绑定网卡与当前默认出口不一致\r\n")
		default:
			buf.WriteString("TUN 绑定网卡与当前默认出口一致\r\n")
		}
	}
	deep := s.recording.until.Load() > time.Now().UnixMilli()
	var startSeq uint64
	if deep {
		startSeq = s.recording.startSeq.Load()
		_, err := s.captureDiagnostics(ctx, false)
		fmt.Fprintf(&buf, "深度记录结束  已恢复默认日志等级 %t\r\n", err == nil)
		if s.isRunning() {
			check, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			stats, err := s.mihomo.readStats(check, false)
			fmt.Fprintf(&buf, "控制接口可用 %t  活动连接 %d\r\n", err == nil, stats.ActiveConnections)
			if s.opts.ProbeExit {
				err := s.testRepairRoute(check)
				fmt.Fprintf(&buf, "代理探测通过 %t\r\n", err == nil)
			}
			if snap, err := s.ReadSnapshot(check); err == nil {
				fmt.Fprintf(&buf, "模式 %s  策略 %s  DNS %s\r\n", snap.Mode, snap.Strategy, snap.Network.DNSMode)
				for _, route := range snap.Network.Exits {
					fmt.Fprintf(&buf, "%s  独立出口 %t\r\n", route.Service, route.Node != snap.CurrentNode)
				}
			}
		}
	}
	if (deep || includeConnections) && s.isRunning() {
		fmt.Fprintf(&buf, "当前本地代理端口 %d\r\n", s.MixedPort())
		read, cancel := context.WithTimeout(ctx, 2*time.Second)
		snapshot, err := s.mihomo.ReadConnections(read)
		cancel()
		if err != nil {
			fmt.Fprintf(&buf, "活动连接读取失败 %s\r\n", toSafeDiagnosticLine(err.Error()))
		} else {
			buf.WriteString(streamSummary(snapshot.Connections))
		}
		if err == nil && includeConnections {
			rows := snapshot.Connections[:min(len(snapshot.Connections), kernelLogBufferCapacity)]
			fmt.Fprintf(&buf, "活动连接（共 %d 条，列出 %d 条）\r\n", len(snapshot.Connections), len(rows))
			for _, row := range rows {
				fmt.Fprintf(&buf, "%s  %s  %s  %s --> %s  IP %s  端口 %s  %s %s  %s\r\n",
					toSafeDiagnosticLine(row.Start), toSafeDiagnosticLine(row.Process), toSafeDiagnosticLine(row.Network), toSafeDiagnosticLine(row.SourceIP), toSafeDiagnosticLine(row.Host), toSafeDiagnosticLine(row.DestinationIP), toSafeDiagnosticLine(row.DestinationPort), toSafeDiagnosticLine(row.Rule), toSafeDiagnosticLine(row.RulePayload), toSafeDiagnosticLine(strings.Join(row.Chains, " → ")))
			}
		}
	}
	entries := s.kernelLogs.Snapshot(0).Entries
	if deep {
		recent := entries
		for len(recent) > 0 && recent[0].Seq <= startSeq {
			recent = recent[1:]
		}
		writeDialDiagnostics(&buf, recent, s.platform, s.mihomo.LoadedInterface())
	}
	var sessions, dialTimeouts int
	for _, line := range entries {
		_, detail, ok := strings.Cut(line.Message, " error: failed to create session: ")
		if ok && containsAny(detail, "timeout", "deadline exceeded") {
			sessions++
			if strings.HasPrefix(detail, "dial tcp ") {
				dialTimeouts++
			}
		}
	}
	if sessions != 0 {
		fmt.Fprintf(&buf, "最近 %d 条内核日志中，代理新会话超时 %d 条，其中连接节点 TCP 超时 %d 条（含重试）\r\n", len(entries), sessions, dialTimeouts)
	}
	if includeConnections || deep {
		var failures upstreamErrors
		buf.WriteString("近期内核日志\r\n")
		for _, line := range entries {
			message := line.Message
			failures.observe(message)
			if !includeConnections {
				message = toSafeExportDiagnosticLine(message)
			}
			fmt.Fprintf(&buf, "%s %s %s\r\n", line.At, line.Level, message)
		}
		if failures.tls+failures.timeout+failures.reset > 0 {
			fmt.Fprintf(&buf, "近期访问 OpenAI 时内核报告的错误  TLS %d  超时 %d  连接重置 %d\r\n", failures.tls, failures.timeout, failures.reset)
		}
	}
	if j := s.logs.journal; j != nil {
		fmt.Fprintf(&buf, "运行事件（本地写入遗漏 %d）\r\n", j.lost.Load())
		for _, e := range j.list() {
			line, _ := json.Marshal(e)
			buf.Write(line)
			buf.WriteString("\r\n")
		}
	}
	return buf.String()
}

type diagnosticRoute interface {
	routeForTarget(netip.Addr, string) string
}

func writeDialDiagnostics(buf *strings.Builder, entries []KernelLogEntry, platform PlatformAdapter, bound string) {
	var dns, tcp, tls, preface, reused, unknown int
	type target struct {
		endpoint netip.AddrPort
		count    int
	}
	var targets []target
	for _, line := range entries {
		if detail, ok := strings.CutPrefix(line.Message, "[AnyTLS] "); ok {
			switch {
			case strings.HasPrefix(detail, "new dns failed"):
				dns++
			case strings.HasPrefix(detail, "new tcp failed"):
				tcp++
			case strings.HasPrefix(detail, "new tls failed"):
				tls++
			case strings.HasPrefix(detail, "new preface failed"):
				preface++
			case strings.HasPrefix(detail, "reused "):
				reused++
			case strings.HasPrefix(detail, "new dial failed"):
				unknown++
			}
		}
		_, tail, ok := strings.Cut(line.Message, " error: failed to create session: dial tcp ")
		if !ok {
			continue
		}
		endpoint, _, _ := strings.Cut(tail, ": ")
		ap, err := netip.ParseAddrPort(endpoint)
		if err != nil || !ap.Addr().IsGlobalUnicast() {
			continue
		}
		i := 0
		for i < len(targets) && targets[i].endpoint != ap {
			i++
		}
		if i < len(targets) {
			targets[i].count++
		} else if i < 8 {
			targets = append(targets, target{ap, 1})
		}
	}
	if dns+tcp+tls+preface+reused+unknown > 0 {
		fmt.Fprintf(buf, "AnyTLS 新连接失败  DNS %d  TCP %d  TLS %d  首包写入 %d  阶段未知 %d  复用次数 %d（含重试）\r\n", dns, tcp, tls, preface, unknown, reused)
	}
	reader, ok := platform.(diagnosticRoute)
	if !ok || len(targets) == 0 {
		return
	}
	buf.WriteString("近期新会话拨号失败（编号仅在本报告有效，路由为导出时查询，不代表实际连通）\r\n")
	for i, t := range targets {
		ip := t.endpoint.Addr().Unmap()
		family, port := "IPv4", "其他端口"
		if ip.Is6() {
			family = "IPv6"
		}
		if t.endpoint.Port() == 443 {
			port = "443"
		}
		fmt.Fprintf(buf, "目标 %d  %s  %s  %d 次  %s\r\n", i+1, family, port, t.count, reader.routeForTarget(ip, bound))
	}
}
