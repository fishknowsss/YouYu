//go:build windows

package install

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestDialogScaleAndRGB(t *testing.T) {
	if got := scalePx(468, 96); got != 468 {
		t.Fatalf("scalePx(468, 96) = %d, want 468", got)
	}
	if got := scalePx(468, 144); got != 702 {
		t.Fatalf("scalePx(468, 144) = %d, want 702", got)
	}
	if got := scalePx(264, 192); got != 528 {
		t.Fatalf("scalePx(264, 192) = %d, want 528", got)
	}
	if got := rgb(245, 246, 250); got != uintptr(245|(246<<8)|(250<<16)) {
		t.Fatalf("unexpected rgb value: %#x", got)
	}
}

func TestGdiPlusOffscreenRenderSmoke(t *testing.T) {
	gp := startGdiPlus()
	defer gp.Close()
	if !gp.available {
		t.Skip("gdiplus.dll unavailable in this environment")
	}
	screenDC, _, _ := uiUser32.NewProc("GetDC").Call(0)
	if screenDC != 0 {
		defer uiUser32.NewProc("ReleaseDC").Call(0, screenDC)
	}
	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		t.Fatal("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(memDC)

	for _, dark := range []bool{false, true} {
		for _, phase := range []dialogPhase{phaseReady, phaseRunning, phaseDone, phaseError} {
			dpi := uint32(96)
			if dark {
				dpi = 144
			}
			l := computeDialogLayout(dpi)
			bmpDC := screenDC
			if bmpDC == 0 {
				bmpDC = memDC
			}
			bmp, _, _ := procCreateCompatibleBitmap.Call(bmpDC, uintptr(l.Client.W), uintptr(l.Client.H))
			if bmp == 0 {
				t.Fatalf("CreateCompatibleBitmap failed for dark=%v phase=%v", dark, phase)
			}
			old, _, _ := procSelectObject.Call(memDC, bmp)
			h := &dialogHost{
				dpi:        dpi,
				gp:         gp,
				palette:    paletteForMode(dark),
				layout:     l,
				displayPct: 62,
				shimmer:    0.45,
				showFocus:  true,
				focus:      hitPrimary,
				state: dialogContent{
					Title:            "更新 YouYu",
					VersionPill:      "v2.2.1",
					Subtitle:         "将安全替换应用文件并自动启动新版，全部订阅与设置保持不变。",
					Path:             `C:\Users\Test\AppData\Local\Programs\YouYu`,
					Notice:           "检测到 YouYu 正在运行，将继续前自动安全关闭",
					NoticeActive:     true,
					CheckVisible:     true,
					Checked:          true,
					CheckLabel:       "创建桌面快捷方式",
					CheckSub:         "随时从桌面一键启动",
					FooterNote:       "仅当前用户 · 无需管理员权限",
					SecondaryLabel:   "取消",
					SecondaryEnabled: true,
					PrimaryLabel:     "立即更新",
					PrimaryEnabled:   true,
					StageText:        "正在解压并校验应用文件...",
					ProgressNote:     "安装位置：C:\\Users\\Test\\AppData\\Local\\Programs\\YouYu",
					ErrorText:        "安装目录正被占用（WebView2 窗口进程），请关闭相关程序后重试",
					Phase:            phase,
					TargetPct:        62,
				},
			}
			h.rebuildResources(dpi)
			h.paintToDC(memDC)
			h.freeFonts()
			_, _, _ = procSelectObject.Call(memDC, old)
			_, _, _ = procDeleteObject.Call(bmp)
		}
	}

	// Verify Restart Manager query runs cleanly on an actual file without crashing or leaking sessions.
	tmp := t.TempDir()
	sample := filepath.Join(tmp, "YouYu.exe")
	if err := os.WriteFile(sample, []byte("stub"), 0o600); err != nil {
		t.Fatal(err)
	}
	if files := collectLockCandidateFiles(tmp, 8); len(files) != 1 {
		t.Fatalf("collectLockCandidateFiles = %v, want 1 file", files)
	}
	_ = queryRestartManager([]string{sample}, uint32(os.Getpid()))
	// Sanity-check RM_PROCESS_INFO exact Win32 ABI size (668 bytes).
	if got := unsafe.Sizeof(rmProcessInfo{}); got != 668 {
		t.Fatalf("sizeof(rmProcessInfo) = %d, want 668", got)
	}
}

func TestExecuteUninstallPreservesUserDataOnRemoveFailure(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	w := tempLocation(t)
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	appData := t.TempDir()
	localAppData := t.TempDir()
	// Register after temp dirs so LIFO cleanup leaves TempDir before RemoveAll on Windows.
	t.Cleanup(func() { _ = os.Chdir(origWD) })
	t.Setenv("APPDATA", appData)
	t.Setenv("LOCALAPPDATA", localAppData)
	userData := filepath.Join(appData, "YouYu", "v2", "settings.json")
	cacheData := filepath.Join(localAppData, "YouYu", "WebView2", "state")
	for p, content := range map[string]string{userData: `{"keep":true}`, cacheData: "webview"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Without a matching uninstall registration, remove fails before commit and
	// user data (both APPDATA and LOCALAPPDATA) must remain untouched.
	committed, err := executeUninstall(context.Background(), w, true, nil)
	if err == nil || committed {
		t.Fatalf("expected unregistered uninstall to fail uncommitted, got committed=%v err=%v", committed, err)
	}
	if data, readErr := os.ReadFile(userData); readErr != nil || string(data) != `{"keep":true}` {
		t.Fatalf("user data was removed despite failed uninstall: data=%q err=%v", data, readErr)
	}
	if data, readErr := os.ReadFile(cacheData); readErr != nil || string(data) != "webview" {
		t.Fatalf("local cache data was removed despite failed uninstall: data=%q err=%v", data, readErr)
	}
}
