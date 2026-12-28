package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	eventFileLimit = 1 << 20
	eventBudget    = 30 << 20
	eventWindow    = 400
)

type eventJournal struct {
	mu     sync.Mutex
	recent [eventWindow]RuntimeEvent
	count  int
	queue  chan RuntimeEvent
	done   chan struct{}
	lost   atomic.Uint64
}

var eventFilename = regexp.MustCompile(`^events-[0-9]{8}-[0-9]{18,20}\.jsonl$`)

func (j *eventJournal) remember(e RuntimeEvent) {
	j.recent[j.count%eventWindow] = e
	j.count++
}

func (j *eventJournal) list() []RuntimeEvent {
	j.mu.Lock()
	defer j.mu.Unlock()
	entries := make([]RuntimeEvent, 0, min(j.count, eventWindow))
	for i := max(0, j.count-eventWindow); i < j.count; i++ {
		entries = append(entries, j.recent[i%eventWindow])
	}
	return entries
}

func (j *eventJournal) record(e RuntimeEvent) {
	if j == nil {
		return
	}
	if e.ID == "" {
		e.ID = randomHex(8)
	}
	if e.At == "" {
		e.At = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if e.Level == "" {
		e.Level = "info"
	}
	sanitizeEvent(&e)
	j.mu.Lock()
	defer j.mu.Unlock()
	j.remember(e)
	if j.queue != nil {
		select {
		case j.queue <- e:
		default:
			j.lost.Add(1)
		}
	}
}

func (j *eventJournal) close() {
	j.mu.Lock()
	if j.queue == nil {
		j.mu.Unlock()
		return
	}
	close(j.queue)
	j.queue = nil
	j.mu.Unlock()
	<-j.done
}

// Only files created by this journal may be rotated. Keep one segment of
// headroom so that a full write can never push the directory over budget.
func pruneEvents(dir string, now time.Time, reserve int64) []string {
	entries, _ := os.ReadDir(dir)
	cutoff := "events-" + now.UTC().AddDate(0, 0, -6).Format("20060102")
	var keep []string
	for i := len(entries) - 1; i >= 0; i-- {
		ent := entries[i]
		if !eventFilename.MatchString(ent.Name()) || !ent.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, ent.Name())
		info, err := ent.Info()
		if err != nil {
			continue
		}
		if ent.Name() < cutoff || info.Size() > eventFileLimit || reserve+info.Size() > eventBudget {
			if os.Remove(path) != nil {
				reserve += info.Size()
			}
			continue
		}
		keep = append(keep, path)
		reserve += info.Size()
	}
	return keep
}

func newEventJournal(base string) *eventJournal {
	dir := filepath.Join(base, "events")
	j := &eventJournal{queue: make(chan RuntimeEvent, 512), done: make(chan struct{})}
	files := pruneEvents(dir, time.Now(), 0)
	var history []RuntimeEvent
	for _, path := range files {
		raw, err := regularFile(path, eventFileLimit)
		if err != nil {
			continue
		}
		for len(raw) > 0 && len(history) < eventWindow {
			i := bytes.LastIndexByte(raw, '\n')
			line := raw[i+1:]
			raw = raw[:max(0, i)]
			var e RuntimeEvent
			if len(line) == 0 || json.Unmarshal(line, &e) != nil || e.ID == "" {
				continue
			}
			if _, err := time.Parse(time.RFC3339Nano, e.At); err != nil {
				continue
			}
			sanitizeEvent(&e)
			history = append(history, e)
		}
		if len(history) == eventWindow {
			break
		}
	}
	for i := len(history) - 1; i >= 0; i-- {
		j.remember(history[i])
	}
	go j.write(dir, j.queue)
	return j
}

func (j *eventJournal) write(dir string, queue <-chan RuntimeEvent) {
	defer close(j.done)
	var file *os.File
	var day string
	size := 0
	closeFile := func() {
		if file != nil {
			file.Close()
			file = nil
		}
	}
	defer closeFile()
	for e := range queue {
		data, err := json.Marshal(e)
		if err != nil {
			continue
		}
		data = append(data, '\n')
		now := time.Now().UTC()
		date := now.Format("20060102")
		if file == nil || date != day || size+len(data) > eventFileLimit {
			closeFile()
			if os.MkdirAll(dir, 0700) != nil {
				j.lost.Add(1)
				continue
			}
			pruneEvents(dir, now, eventFileLimit)
			path := filepath.Join(dir, fmt.Sprintf("events-%s-%d.jsonl", date, now.UnixNano()))
			file, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				j.lost.Add(1)
				continue
			}
			day, size = date, 0
		}
		n, err := file.Write(data)
		size += n
		if err != nil {
			j.lost.Add(1)
			closeFile()
		}
	}
}

func eventCategory(msg string) string {
	switch {
	case containsAny(msg, "TUN", "隧道"):
		return "TUN"
	case containsAny(msg, "代理设置", "系统代理", "所有权"):
		return "系统代理"
	case containsAny(msg, "DNS", "解析"):
		return "DNS"
	case containsAny(msg, "端口", "listen"):
		return "端口"
	case strings.Contains(msg, "订阅"):
		return "订阅"
	case containsAny(msg, "分流", "GitHub", "AI"):
		return "分流"
	case containsAny(msg, "节点", "选点"):
		return "节点"
	case containsAny(msg, "规则", "MRS"):
		return "规则"
	case containsAny(msg, "TCP", "TLS", "dial", "tcp", "tls"):
		return "TCP/TLS"
	case containsAny(msg, "mihomo", "内核"):
		return "内核"
	case strings.Contains(msg, "更新"):
		return "更新"
	case strings.Contains(msg, "设置"):
		return "设置"
	case containsAny(msg, "网络", "唤醒", "休眠"):
		return "网络"
	default:
		return "后台"
	}
}

type eventContextKey struct{}

var operationLabels = map[string]struct{ category, stage string }{
	"saveSettings":              {"设置", "保存偏好"},
	"resetSettings":             {"设置", "恢复默认"},
	"setOpenAtLogin":            {"设置", "开机自启"},
	"restoreBackup":             {"设置", "恢复备份"},
	"exportBackup":              {"设置", "导出备份"},
	"start":                     {"网络", "启动代理"},
	"stop":                      {"网络", "停止代理"},
	"repair":                    {"网络", "修复网络"},
	"resumeNetwork":             {"网络", "唤醒恢复"},
	"prepareSleep":              {"网络", "准备休眠"},
	"setMode":                   {"网络", "切换模式"},
	"closeConnection":           {"网络", "断开连接"},
	"closeConnections":          {"网络", "全部断开"},
	"selectNode":                {"节点", "手动选择"},
	"selectStrategy":            {"节点", "切换策略"},
	"selectBestAutoNode":        {"节点", "自动选择"},
	"testNode":                  {"节点", "测试延迟"},
	"testAllNodes":              {"节点", "批量测速"},
	"testNodeBandwidth":         {"节点", "测试带宽"},
	"toggleFavoriteNode":        {"节点", "调整收藏"},
	"cancelNodeTests":           {"节点", "停止测速"},
	"saveSubscriptionProfile":   {"订阅", "保存来源"},
	"deleteSubscriptionProfile": {"订阅", "删除来源"},
	"selectSubscriptionProfile": {"订阅", "切换来源"},
	"updateSubscription":        {"订阅", "更新内容"},
	"restoreSubscription":       {"订阅", "恢复版本"},
	"addUserRule":               {"规则", "保存规则"},
	"removeUserRule":            {"规则", "移除规则"},
	"testRuleMatch":             {"规则", "命中测试"},
	"prepareUpdate":             {"更新", "准备安装"},
	"cancelUpdate":              {"更新", "取消安装"},
	"checkForUpdates":           {"更新", "检查版本"},
	"installUpdate":             {"更新", "安装新版"},
	"testConnectivity":          {"TCP/TLS", "单站测试"},
	"testAllConnectivity":       {"TCP/TLS", "批量测试"},
	"recordDiagnostics":         {"诊断", "详细记录"},
	"exportDiagnostics":         {"诊断", "导出报告"},
	"setKernelLogLevel":         {"诊断", "调整日志级别"},
	"cancelOperation":           {"后台", "取消任务"},
}

func (s *Service) traceOperation(ctx context.Context, method string) (context.Context, func(error)) {
	if s.logs == nil || s.logs.journal == nil {
		return ctx, nil
	}
	label, ok := operationLabels[method]
	if !ok {
		return ctx, nil
	}
	started := time.Now()
	before, _, _, _ := s.snapshotStatus()
	e := RuntimeEvent{ID: randomHex(8), Category: label.category, Stage: label.stage, Before: before, Message: "开始"}
	s.logs.journal.record(e)
	return context.WithValue(ctx, eventContextKey{}, e.ID), func(err error) {
		e.DurationMs = time.Since(started).Milliseconds()
		e.After, _, _, _ = s.snapshotStatus()
		e.Message = "已完成"
		e.Outcome = "成功"
		if err != nil {
			e.Level = "error"
			e.Message = "未完成"
			e.Outcome = "失败"
			e.Error = err.Error()
			if errors.Is(err, context.Canceled) {
				e.Level = "info"
				e.Outcome = "取消"
			}
		}
		s.logs.journal.record(e)
	}
}

func (s *Service) eventStep(ctx context.Context, category, stage string, started time.Time, err *error) {
	if s.logs == nil || s.logs.journal == nil {
		return
	}
	id, _ := ctx.Value(eventContextKey{}).(string)
	e := RuntimeEvent{ID: id, Category: category, Stage: stage, Message: "已完成", Outcome: "成功", DurationMs: time.Since(started).Milliseconds()}
	if *err != nil {
		e.Message = "未完成"
		e.Outcome = "失败"
		e.Level = "error"
		e.Error = (*err).Error()
	}
	s.logs.journal.record(e)
}

func (s *Service) RecordUpdate(previous string, state AppUpdateSnapshot) {
	e := RuntimeEvent{Category: "更新", Stage: "状态变化", Before: previous, After: state.Status, Message: state.Message}
	if state.Status == "failed" {
		e.Level = "error"
		e.Error = state.Message
		e.Reason = previous
	}
	s.logs.journal.record(e)
}

func sanitizeEvent(e *RuntimeEvent) {
	for _, v := range []*string{&e.Category, &e.Stage, &e.Message, &e.Before, &e.After, &e.Reason, &e.Error, &e.Outcome} {
		if *v != "" {
			*v = boundString(toSafeExportDiagnosticLine(*v), 2048)
		}
	}
}

type UpdateCheckTrace struct {
	journal   *eventJournal
	id, stage string
	start     time.Time
}

func (s *Service) BeginUpdateCheck(stage string) *UpdateCheckTrace {
	if s == nil || s.logs == nil || s.logs.journal == nil {
		return nil
	}
	return &UpdateCheckTrace{journal: s.logs.journal, id: randomHex(8), stage: stage, start: time.Now()}
}

func (u *UpdateCheckTrace) Step(detail string) {
	if u == nil {
		return
	}
	u.journal.record(RuntimeEvent{ID: u.id, Category: "更新", Stage: u.stage, Message: detail, DurationMs: time.Since(u.start).Milliseconds()})
}

func (u *UpdateCheckTrace) Finish(err error, retry time.Duration) {
	if u == nil {
		return
	}
	e := RuntimeEvent{ID: u.id, Category: "更新", Stage: u.stage, Message: "已完成", Outcome: "成功", DurationMs: time.Since(u.start).Milliseconds()}
	if errors.Is(err, context.Canceled) {
		e.Message, e.Outcome = "已取消", "取消"
	} else if err != nil {
		e.Message, e.Level, e.Error, e.Outcome = "未完成", "warn", err.Error(), "失败"
		if retry > 0 && retry < time.Minute {
			e.Message = "网络恢复后即将重试"
		} else if retry > 0 && retry < 24*time.Hour {
			e.Message = fmt.Sprintf("将在 %d 分钟后重试", int(retry.Minutes()))
		}
	}
	u.journal.record(e)
}
