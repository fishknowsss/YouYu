package install

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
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
	installedVersion string
	inspect          func() (runningAppSummary, error)
	checkIdle        func() error
	waitWebView      func(context.Context) error
	sendQuitSignal   func(context.Context) error
	legacyFallback   func(normalPIDs []uint32)
	reapDeadlocked   func(normalPIDs []uint32, initial bool) int
	sleep            func(time.Duration)
	now              func() time.Time
	graceWait        time.Duration
	totalWait        time.Duration
	pollInterval     time.Duration
}

const winStillActive uint32 = 259

// isDeadlockedExitCandidate identifies a process that already entered
// ExitProcess (exit code no longer STILL_ACTIVE, all other threads terminated)
// yet never exited because LdrShutdownProcess re-entered Go's exitLock.
func isDeadlockedExitCandidate(alive bool, exitCode, threads uint32) bool {
	return alive && exitCode != winStillActive && threads <= 1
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

	if h.reapDeadlocked != nil && h.reapDeadlocked(summary.NormalPIDs, true) > 0 {
		summary, err = h.inspect()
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
	}

	if h.sendQuitSignal != nil {
		if err := h.sendQuitSignal(ctx); err != nil {
			return err
		}
	}

	start := h.now()
	graceDeadline := start.Add(h.graceWait)
	deadline := start.Add(h.totalWait)
	// A slow modern shutdown can still be restoring proxy settings or
	// dispatching WebView callbacks. WM_QUIT would bypass that work.
	fallbackSent := bundle.Newer(h.installedVersion, "2.1.0")

	for {
		if err := h.checkIdle(); err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		now := h.now()
		var cur runningAppSummary
		var curErr error
		if h.reapDeadlocked != nil || (!fallbackSent && !now.Before(graceDeadline)) {
			cur, curErr = h.inspect()
		}
		if h.reapDeadlocked != nil && curErr == nil && len(cur.NormalPIDs) > 0 {
			if h.reapDeadlocked(cur.NormalPIDs, false) > 0 {
				if err := h.checkIdle(); err == nil {
					return nil
				}
				cur, curErr = h.inspect()
			}
		}
		if !fallbackSent && !now.Before(graceDeadline) {
			fallbackSent = true
			if curErr == nil && len(cur.NormalPIDs) > 0 && h.legacyFallback != nil {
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

func IsLegacyLoginTaskXML(data []byte, sid string) bool {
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
		Owners   []string `xml:"Principals>Principal>UserId"`
		Enabled  *bool    `xml:"Settings>Enabled"`
		Triggers struct {
			Logon []struct {
				Enabled *bool
				User    string `xml:"UserId"`
			} `xml:"LogonTrigger"`
			Other []struct{} `xml:",any"`
		}
		Actions struct {
			Exec  []struct{ Command, Arguments string }
			Other []struct{} `xml:",any"`
		}
	}
	// Deleting a task removes every action and trigger, including unrelated ones.
	if xml.Unmarshal(data[start:], &task) != nil || len(task.Owners) != 1 ||
		len(task.Triggers.Logon) != 1 || len(task.Triggers.Other) != 0 ||
		len(task.Actions.Exec) != 1 || len(task.Actions.Other) != 0 {
		return false
	}
	logon, action := task.Triggers.Logon[0], task.Actions.Exec[0]
	if task.Enabled != nil && !*task.Enabled || logon.Enabled != nil && !*logon.Enabled ||
		!strings.EqualFold(strings.TrimSpace(task.Owners[0]), sid) || logon.User != "" && !strings.EqualFold(strings.TrimSpace(logon.User), sid) {
		return false
	}
	cmdPath := strings.Trim(strings.TrimSpace(action.Command), `"`)
	base := cmdPath
	if idx := strings.LastIndexAny(base, `\/`); idx >= 0 {
		base = base[idx+1:]
	}
	return strings.EqualFold(base, "YouYu.exe") && isLegacyBackgroundArg(action.Arguments)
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

type procNode struct {
	PID       uint32
	ParentPID uint32
	Threads   uint32
	ExeName   string
}

// collectDescendantPIDs performs a cycle-safe BFS from rootPID across nodes.
// All descendants are traversed even if an intermediate node does not match
// filter, while only matching nodes (or all nodes when filter is nil) are
// returned. rootPID and selfPID are never included.
func collectDescendantPIDs(rootPID, selfPID uint32, nodes []procNode, filter func(exeName string) bool) []uint32 {
	if rootPID == 0 || len(nodes) == 0 {
		return nil
	}
	children := make(map[uint32][]procNode, len(nodes))
	for _, n := range nodes {
		if n.PID == 0 || n.PID == n.ParentPID {
			continue
		}
		children[n.ParentPID] = append(children[n.ParentPID], n)
	}
	visited := map[uint32]bool{rootPID: true}
	if selfPID != 0 {
		visited[selfPID] = true
	}
	queue := []uint32{rootPID}
	var out []uint32
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range children[cur] {
			if visited[child.PID] {
				continue
			}
			visited[child.PID] = true
			queue = append(queue, child.PID)
			if filter == nil || filter(child.ExeName) {
				out = append(out, child.PID)
			}
		}
	}
	return out
}

func isWebViewExeName(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "msedgewebview2.exe")
}

func friendlyLockingProcessName(raw string) string {
	name := strings.TrimSpace(raw)
	if name == "" {
		return ""
	}
	if idx := strings.LastIndexAny(name, `\/`); idx >= 0 {
		name = name[idx+1:]
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	switch strings.ToLower(name) {
	case "msedgewebview2.exe":
		return "WebView2 窗口进程"
	case "mihomo.exe":
		return "YouYu 代理内核"
	case "youyu.exe":
		return "YouYu"
	case "explorer.exe":
		return "文件资源管理器"
	case "searchindexer.exe", "searchprotocolhost.exe", "searchfilterhost.exe":
		return "Windows 搜索索引"
	case "msmpeng.exe":
		return "Windows 安全中心"
	}
	runes := []rune(name)
	if len(runes) > 40 {
		name = string(runes[:40])
	}
	return name
}

func formatLockingProcessNames(rawNames []string) string {
	seen := make(map[string]bool, len(rawNames))
	names := make([]string, 0, 3)
	overflow := false
	for _, raw := range rawNames {
		label := friendlyLockingProcessName(raw)
		if label == "" {
			continue
		}
		key := strings.ToLower(label)
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(names) >= 3 {
			overflow = true
			break
		}
		names = append(names, label)
	}
	if len(names) == 0 {
		return ""
	}
	joined := strings.Join(names, "、")
	if overflow {
		joined += " 等"
	}
	return joined
}

func describeDirLockErrorMessage(fallback string, rawNames []string) string {
	if formatted := formatLockingProcessNames(rawNames); formatted != "" {
		return "安装目录正被占用（" + formatted + "），请关闭相关程序后重试"
	}
	return fallback
}

const (
	cleanupPrefix     = ".youyu-uninstall-"
	updateStagePrefix = "YouYu-update-"
)

func tempNumber(s string, bits int) bool {
	n, err := strconv.ParseUint(s, 10, bits)
	return err == nil && strconv.FormatUint(n, 10) == s
}

func privateSuffix(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Names only identify candidates. No prefix conveys ownership of any contents.
func isOwnedStagingArtifact(name, exclude string) bool {
	if name == "" || strings.EqualFold(name, exclude) {
		return false
	}
	if name == ".YouYu.previous" {
		return true
	}
	if suffix, ok := strings.CutPrefix(name, ".YouYu-legacy-"); ok {
		return tempNumber(suffix, 64)
	}
	if suffix, ok := strings.CutPrefix(name, cleanupPrefix); ok {
		return tempNumber(suffix, 32) || privateSuffix(suffix)
	}
	suffix, ok := strings.CutPrefix(name, ".youyu-")
	return ok && tempNumber(suffix, 32)
}

func isOwnedUpdateTempDir(name string) bool {
	suffix, ok := strings.CutPrefix(name, updateStagePrefix)
	return ok && (tempNumber(suffix, 32) || privateSuffix(suffix))
}

// parentWorkDirForExe returns the parent of the application folder (e.g.
// %LOCALAPPDATA%\Programs for ...\Programs\YouYu\YouYu.exe) so shortcuts and
// launched processes never hold a working-directory handle on the install dir.
func parentWorkDirForExe(entry string) string {
	appDir := filepath.Dir(filepath.Clean(entry))
	parent := filepath.Dir(appDir)
	if parent != "" && parent != appDir {
		return parent
	}
	return appDir
}
