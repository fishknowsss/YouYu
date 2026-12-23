package install

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
)

type processRecord struct {
	PID          uint32
	ParentPID    uint32
	SessionID    uint32
	HasSession   bool
	ImagePath    string
	Elevated     bool
	AccessDenied bool
}

type runningAppSummary struct {
	NormalPIDs         []uint32
	HelperPIDs         []uint32
	StandaloneElevated bool
}

func (s runningAppSummary) any() bool {
	return len(s.NormalPIDs) > 0 || len(s.HelperPIDs) > 0 || s.StandaloneElevated
}

type closeRunningHooks struct {
	inspect        func() (runningAppSummary, error)
	checkIdle      func() error
	waitWebView    func(context.Context) error
	sendQuitSignal func(context.Context) error
	legacyFallback func(normalPIDs []uint32)
	sleep          func(time.Duration)
	now            func() time.Time
	graceWait      time.Duration
	totalWait      time.Duration
	pollInterval   time.Duration
}

// closeRunningWithHooks prefers the v2.1.1+ single-instance graceful quit
// handoff and only falls back to WM_CLOSE/WM_QUIT for surviving non-elevated
// legacy (<= v2.1.0) main processes after graceWait. Elevated TUN helpers are
// never signaled directly; they exit automatically when their parent closes.
func closeRunningWithHooks(ctx context.Context, h closeRunningHooks) error {
	if h.now == nil {
		h.now = time.Now
	}
	if h.sleep == nil {
		h.sleep = time.Sleep
	}
	if h.graceWait <= 0 {
		h.graceWait = 2500 * time.Millisecond
	}
	if h.totalWait <= 0 {
		h.totalWait = 10 * time.Second
	}
	if h.pollInterval <= 0 {
		h.pollInterval = 150 * time.Millisecond
	}

	summary, err := h.inspect()
	if err != nil {
		return err
	}
	if !summary.any() {
		if h.waitWebView != nil {
			return h.waitWebView(ctx)
		}
		return nil
	}
	if len(summary.NormalPIDs) == 0 {
		return errors.New("当前运行的 YouYu 拥有管理员权限，请先从托盘退出后重试")
	}

	if h.sendQuitSignal != nil {
		if err := h.sendQuitSignal(ctx); err != nil {
			return err
		}
	}

	start := h.now()
	graceDeadline := start.Add(h.graceWait)
	deadline := start.Add(h.totalWait)
	fallbackSent := false

	for {
		if err := h.checkIdle(); err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		now := h.now()
		if !fallbackSent && !now.Before(graceDeadline) {
			fallbackSent = true
			if cur, checkErr := h.inspect(); checkErr == nil && len(cur.NormalPIDs) > 0 && h.legacyFallback != nil {
				h.legacyFallback(cur.NormalPIDs)
			}
		}
		if now.After(deadline) {
			if cur, checkErr := h.inspect(); checkErr == nil && len(cur.NormalPIDs) == 0 && cur.StandaloneElevated {
				return errors.New("当前运行的 YouYu 拥有管理员权限，请先从托盘退出后重试")
			}
			return errors.New("未能自动关闭正在运行的 YouYu，请先从托盘退出后重试")
		}
		h.sleep(h.pollInterval)
	}
}

// classifyRunningApp filters candidate YouYu.exe processes to the current
// session and installation path, separating non-elevated main instances from
// their elevated TUN helper children and standalone elevated instances.
func classifyRunningApp(
	selfPID, selfSession uint32,
	targetExe string,
	records []processRecord,
	matchPath func(a, b string) bool,
) runningAppSummary {
	if matchPath == nil {
		matchPath = func(a, b string) bool {
			return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
		}
	}
	var summary runningAppSummary
	normalSet := make(map[uint32]bool)
	var elevatedCandidates []processRecord

	for _, rec := range records {
		if rec.PID == 0 || rec.PID == selfPID {
			continue
		}
		if rec.HasSession && rec.SessionID != selfSession {
			continue
		}
		if rec.AccessDenied {
			elevatedCandidates = append(elevatedCandidates, rec)
			continue
		}
		if targetExe == "" || rec.ImagePath == "" || !matchPath(rec.ImagePath, targetExe) {
			continue
		}
		if rec.Elevated {
			elevatedCandidates = append(elevatedCandidates, rec)
			continue
		}
		summary.NormalPIDs = append(summary.NormalPIDs, rec.PID)
		normalSet[rec.PID] = true
	}

	for _, rec := range elevatedCandidates {
		if normalSet[rec.ParentPID] {
			summary.HelperPIDs = append(summary.HelperPIDs, rec.PID)
		} else if !rec.AccessDenied || (targetExe != "" && rec.HasSession && rec.SessionID == selfSession) {
			summary.StandaloneElevated = true
		}
	}
	return summary
}

func isLegacyBackgroundArg(arg string) bool {
	arg = strings.TrimSpace(arg)
	return arg == "--hidden" || arg == "--startup"
}

func isLegacyLoginTaskXML(data []byte, sid string) bool {
	if sid == "" || len(data) == 0 {
		return false
	}
	if len(data) > 1 && (data[1] == 0 || bytes.HasPrefix(data, []byte{0xff, 0xfe})) {
		units := make([]uint16, len(data)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		if len(units) > 0 && units[0] == 0xfeff {
			units = units[1:]
		}
		data = []byte(string(utf16.Decode(units)))
	}
	start := bytes.Index(data, []byte("<Task"))
	if start < 0 {
		return false
	}
	var task struct {
		Owner   string `xml:"Principals>Principal>UserId"`
		Enabled *bool  `xml:"Settings>Enabled"`
		Logon   *struct {
			Enabled *bool  `xml:"Enabled"`
			User    string `xml:"UserId"`
		} `xml:"Triggers>LogonTrigger"`
		Command   string `xml:"Actions>Exec>Command"`
		Arguments string `xml:"Actions>Exec>Arguments"`
	}
	if xml.Unmarshal(data[start:], &task) != nil || task.Logon == nil ||
		task.Enabled != nil && !*task.Enabled || task.Logon.Enabled != nil && !*task.Logon.Enabled ||
		!strings.EqualFold(strings.TrimSpace(task.Owner), sid) ||
		task.Logon.User != "" && !strings.EqualFold(strings.TrimSpace(task.Logon.User), sid) {
		return false
	}
	cmdPath := strings.Trim(strings.TrimSpace(task.Command), `"`)
	base := cmdPath
	if idx := strings.LastIndexAny(base, `\/`); idx >= 0 {
		base = base[idx+1:]
	}
	return strings.EqualFold(base, "YouYu.exe") && isLegacyBackgroundArg(task.Arguments)
}

func collectCommittedErrorReasons(err error, seen map[string]bool, out *[]string) {
	if err == nil {
		return
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		for _, sub := range multi.Unwrap() {
			collectCommittedErrorReasons(sub, seen, out)
		}
		return
	}
	var reason string
	switch err.(type) {
	case *os.LinkError, *os.PathError:
		reason = "安装目录被占用或无法访问"
	case syscall.Errno:
		reason = "快捷方式或系统注册更新失败"
	default:
		reason = strings.TrimRight(strings.TrimSpace(strings.ReplaceAll(err.Error(), "\n", "；")), "。.")
	}
	if reason == "" || seen[reason] {
		return
	}
	seen[reason] = true
	*out = append(*out, reason)
}

// formatCommittedUpdateError surfaces the concrete user-readable failure reason
// after an update swap has started while keeping the rollback/backup guidance.
func formatCommittedUpdateError(err error) string {
	var reasons []string
	collectCommittedErrorReasons(err, map[string]bool{}, &reasons)
	if len(reasons) == 0 {
		return "新版启动失败，请检查原版本或备份。"
	}
	return "更新未能完成：" + strings.Join(reasons, "；") + "。\n\n请检查原版本或备份。"
}
