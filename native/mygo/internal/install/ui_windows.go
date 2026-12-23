//go:build windows

package install

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

const (
	wmInstallProgress = wmApp + 1
	wmInstallDone     = wmApp + 2
)

type installDialog struct {
	loc        windowsLocation
	data       string
	version    string
	prevVer    string
	updating   bool
	running    bool
	installing bool
	done       bool
	exitCode   int

	host *dialogHost

	mu        sync.Mutex
	stageText string
	lastErr   error
	committed bool
}

var activeDialog *installDialog

func runInstallDialog(w windowsLocation, data, version string) int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	existing, existingErr := bundle.ReadProduct(w.dir, bundle.Windows)
	dlg := &installDialog{
		loc:      w,
		data:     data,
		version:  version,
		updating: existingErr == nil,
		running:  w.hasRunningApp(),
	}
	if existingErr == nil {
		dlg.prevVer = existing.Version
	}

	title := "安装 YouYu"
	action := "立即安装"
	subtitle := "将为当前用户安装并自动启动，原订阅与个人设置会完整保留。"
	if dlg.updating {
		title = "更新 YouYu"
		action = "立即更新"
		subtitle = "将安全替换应用文件并自动启动新版，全部订阅与设置保持不变。"
	}
	notice := "仅当前用户安装，无需管理员权限"
	noticeActive := false
	if dlg.running {
		notice = "检测到 YouYu 正在运行，将继续前自动安全关闭"
		noticeActive = true
	} else if dlg.prevVer != "" {
		notice = "当前已安装 v" + dlg.prevVer + "，更新后保留全部数据"
	}

	wantDesktop := false
	if w.desktopLink != "" {
		if _, err := os.Stat(w.desktopLink); err == nil || !dlg.updating {
			wantDesktop = true
		}
	}

	initial := dialogContent{
		Title:            title,
		VersionPill:      "v" + version,
		Subtitle:         subtitle,
		Path:             w.dir,
		Notice:           notice,
		NoticeActive:     noticeActive,
		CheckVisible:     w.desktopLink != "",
		Checked:          wantDesktop,
		CheckLabel:       "创建桌面快捷方式",
		CheckSub:         "随时从桌面一键启动，并在开始菜单同步更新快捷方式",
		FooterNote:       "仅当前用户 · 无需管理员权限",
		SecondaryLabel:   "取消",
		SecondaryEnabled: true,
		PrimaryLabel:     action,
		PrimaryEnabled:   true,
		DefaultAction:    hitPrimary,
		Phase:            phaseReady,
	}
	initial.OnPrimary = dlg.startInstall
	initial.OnSecondary = dlg.cancelDialog

	host := newDialogHost("YouYuSetupWindow", "YouYu 安装程序", initial)
	if host == nil {
		if !message("为当前用户安装 YouYu "+version+" 并打开应用？\n\n个人数据会完整保留。", windows.MB_YESNO|windows.MB_ICONQUESTION) {
			return 0
		}
		if err := w.applyWithProgress(strings.NewReader(data), version, false, new(bool), nil); err != nil {
			message("未能完成安装。\n\n"+err.Error(), windows.MB_OK|windows.MB_ICONWARNING)
			return 1
		}
		return 0
	}
	defer host.Close()

	dlg.host = host
	activeDialog = dlg
	defer func() { activeDialog = nil }()

	host.run()
	return dlg.exitCode
}

func (d *installDialog) cancelDialog() {
	if d.installing && !d.done {
		return
	}
	_, _, _ = procDestroyWindow.Call(uintptr(d.host.hwnd))
}

func (d *installDialog) startInstall() {
	if d.installing || d.done {
		return
	}
	d.installing = true
	loc := d.loc
	loc.wantDesktop = d.host.state.Checked

	title := "正在安装 YouYu"
	if d.updating {
		title = "正在更新 YouYu"
	}
	d.host.setCloseLocked(true)
	d.host.state.Phase = phaseRunning
	d.host.state.Title = title
	d.host.state.Subtitle = "正在后台安全完成文件校验与替换，请稍候。"
	d.host.state.StageText = "正在准备安装环境..."
	d.host.state.ProgressNote = "安装位置：" + loc.dir + "\n正在自动处理，请勿强制关闭窗口。"
	d.host.state.TargetPct = 8
	d.host.state.PrimaryEnabled = false
	d.host.state.SecondaryEnabled = false
	d.host.state.FooterNote = "正在执行，请稍候..."
	d.host.displayPct = 4
	d.host.ensureAnimationTimer()
	d.host.invalidate()

	postProgress := func(pct int, stage string) {
		d.mu.Lock()
		d.stageText = stage
		d.mu.Unlock()
		_, _, _ = procPostMessageW.Call(uintptr(d.host.hwnd), wmInstallProgress, uintptr(pct), 0)
	}

	go func() {
		ctx := context.Background()
		if loc.hasRunningApp() {
			postProgress(12, "正在安全关闭运行中的 YouYu...")
			if err := loc.closeRunning(ctx); err != nil {
				d.finishAsync(err, false)
				return
			}
		}
		committed := false
		err := loc.applyWithProgress(strings.NewReader(d.data), d.version, false, &committed, postProgress)
		d.finishAsync(err, committed)
	}()
}

func (d *installDialog) finishAsync(err error, committed bool) {
	d.mu.Lock()
	d.lastErr = err
	d.committed = committed
	d.mu.Unlock()
	_, _, _ = procPostMessageW.Call(uintptr(d.host.hwnd), wmInstallDone, 0, 0)
}

func (d *installDialog) onProgressMessage(pct int) {
	d.mu.Lock()
	stage := d.stageText
	d.mu.Unlock()
	if float64(pct) > d.host.state.TargetPct {
		d.host.state.TargetPct = float64(pct)
	}
	if stage != "" {
		d.host.state.StageText = stage
	}
	d.host.ensureAnimationTimer()
	d.host.invalidate()
}

func (d *installDialog) onDoneMessage() {
	d.mu.Lock()
	err := d.lastErr
	committed := d.committed
	d.mu.Unlock()

	if err == nil {
		d.done = true
		d.exitCode = 0
		d.host.setCloseLocked(false)
		doneTitle := "YouYu 安装完成"
		if d.updating {
			doneTitle = "YouYu 更新完成"
		}
		d.host.state.Phase = phaseDone
		d.host.state.Title = doneTitle
		d.host.state.Subtitle = "新版应用已成功启动，本窗口即将自动关闭。"
		d.host.state.StageText = "安装与启动已全部完成"
		d.host.state.ProgressNote = "安装位置：" + d.loc.dir
		d.host.state.FooterNote = "全部个人订阅与设置已完整保留"
		d.host.state.TargetPct = 100
		d.host.displayPct = 100
		d.host.ensureAnimationTimer()
		d.host.invalidate()
		hwnd := d.host.hwnd
		go func() {
			time.Sleep(450 * time.Millisecond)
			_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
		}()
		return
	}

	d.installing = false
	d.exitCode = 1
	d.host.setCloseLocked(false)
	text := err.Error()
	if errors.Is(err, ErrWebViewBusy) {
		text = ErrWebViewBusy.Error()
	} else if committed {
		text = formatCommittedUpdateError(err)
	}
	failTitle := "未能完成安装"
	if d.updating {
		failTitle = "未能完成更新"
	}
	d.host.state.Phase = phaseError
	d.host.state.Title = failTitle
	d.host.state.Subtitle = "原有个人订阅与设置未受影响，解决问题后可直接重试。"
	d.host.state.ErrorText = text
	d.host.state.ErrorFooterHint = "解决问题后可点击“重试”，原有个人数据未受影响"
	d.host.state.FooterNote = "原有应用与个人数据已保留"
	d.host.state.PrimaryLabel = "重试"
	d.host.state.SecondaryLabel = "关闭"
	d.host.state.PrimaryEnabled = true
	d.host.state.SecondaryEnabled = true
	d.host.ensureAnimationTimer()
	d.host.invalidate()
}
