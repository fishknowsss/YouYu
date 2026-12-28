package biz

import (
	"context"
	"encoding/json"
	"fmt"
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
	deep := s.recording.until.Load() != 0
	if deep {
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
	if includeConnections && s.isRunning() {
		read, cancel := context.WithTimeout(ctx, 2*time.Second)
		snapshot, err := s.mihomo.ReadConnections(read)
		cancel()
		if err != nil {
			fmt.Fprintf(&buf, "活动连接读取失败 %s\r\n", toSafeDiagnosticLine(err.Error()))
		} else {
			rows := snapshot.Connections[:min(len(snapshot.Connections), kernelLogBufferCapacity)]
			fmt.Fprintf(&buf, "活动连接（共 %d 条，列出 %d 条）\r\n", len(snapshot.Connections), len(rows))
			for _, row := range rows {
				fmt.Fprintf(&buf, "%s  %s  %s  %s --> %s  IP %s  端口 %s  %s %s  %s\r\n",
					toSafeDiagnosticLine(row.Start), toSafeDiagnosticLine(row.Process), toSafeDiagnosticLine(row.Network), toSafeDiagnosticLine(row.SourceIP), toSafeDiagnosticLine(row.Host), toSafeDiagnosticLine(row.DestinationIP), toSafeDiagnosticLine(row.DestinationPort), toSafeDiagnosticLine(row.Rule), toSafeDiagnosticLine(row.RulePayload), toSafeDiagnosticLine(strings.Join(row.Chains, " → ")))
			}
		}
	}
	if includeConnections || deep {
		buf.WriteString("近期内核日志\r\n")
		for _, line := range s.kernelLogs.Snapshot(0).Entries {
			message := line.Message
			if !includeConnections {
				message = toSafeExportDiagnosticLine(message)
			}
			fmt.Fprintf(&buf, "%s %s %s\r\n", line.At, line.Level, message)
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
