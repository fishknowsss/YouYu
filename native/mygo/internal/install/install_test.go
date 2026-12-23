package install

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func TestPlanBeforeInspectRunsUnderLockAndRollsBack(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "YouYu.app")
	var ran, rolledBack bool
	p := Plan{
		Destination: dest,
		Target:      bundle.Mac,
		Version:     "2.0.2",
		BeforeInspect: func() (func() error, error) {
			ran = true
			return func() error {
				rolledBack = true
				return nil
			}, nil
		},
		Activate: func(context.Context, string, string) error { return nil },
	}
	// Invalid archive forces Apply to fail after BeforeInspect succeeds; rollback must run.
	err := p.Apply(context.Background(), bytes.NewReader([]byte("not-a-valid-bundle")))
	if err == nil {
		t.Fatal("expected invalid archive to fail Apply")
	}
	if !ran || !rolledBack {
		t.Fatalf("BeforeInspect ran=%v rolledBack=%v, want both true", ran, rolledBack)
	}

	// Failure inside BeforeInspect itself aborts cleanly without inspecting Destination.
	boom := errors.New("pre-check failed")
	p.BeforeInspect = func() (func() error, error) {
		return nil, boom
	}
	if err := os.WriteFile(dest, []byte("unrelated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := p.Apply(context.Background(), bytes.NewReader(nil)); !errors.Is(got, boom) {
		t.Fatalf("expected BeforeInspect error %v, got %v", boom, got)
	}
}

func TestInspectIfPresentToleratesExtraFilesAndRejectsNonDir(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "YouYu")
	if err := os.MkdirAll(filepath.Join(dest, "resources"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "YouYu.exe"), []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := `{"schema":2,"name":"YouYu","version":"2.0.4","target":"windows-x64","coreSha256":"` +
		`0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","sourceSha256":"` +
		`0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`
	if err := os.WriteFile(filepath.Join(dest, "resources", "YouYu.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "desktop.ini"), []byte("shell"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := inspectIfPresent(dest, bundle.Windows)
	if err != nil || got == nil || got.Version != "2.0.4" {
		t.Fatalf("expected extra OS file to be tolerated, got=%v err=%v", got, err)
	}

	fileDest := filepath.Join(parent, "not-a-dir")
	if err := os.WriteFile(fileDest, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectIfPresent(fileDest, bundle.Windows); err == nil {
		t.Fatal("expected regular file to be rejected")
	}
}

func TestInspectBackupRequiresFullBundleInventory(t *testing.T) {
	parent := t.TempDir()
	prev := filepath.Join(parent, ".YouYu.previous")
	if err := os.MkdirAll(filepath.Join(prev, "resources"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prev, "YouYu.exe"), []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := `{"schema":2,"name":"YouYu","version":"2.1.0","target":"windows-x64","coreSha256":"` +
		`0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","sourceSha256":"` +
		`0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`
	if err := os.WriteFile(filepath.Join(prev, "resources", "YouYu.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	// A half-deleted .previous tree with only YouYu.exe + YouYu.json passes ReadProduct
	// but MUST be rejected by inspectBackupIfPresent (full bundle.Inventory).
	if _, err := inspectIfPresent(prev, bundle.Windows); err != nil {
		t.Fatalf("precondition ReadProduct unexpectedly failed: %v", err)
	}
	if _, err := inspectBackupIfPresent(prev, bundle.Windows); err == nil {
		t.Fatal("partial .previous backup accepted without full bundle.Inventory")
	}

	// Plan.Apply must retire this partial .previous instead of restoring it over missing dest.
	dest := filepath.Join(parent, "YouYu")
	p := Plan{
		Destination: dest,
		Target:      bundle.Windows,
		Version:     "2.1.1",
		Activate:    func(context.Context, string, string) error { return nil },
	}
	_ = p.Apply(context.Background(), bytes.NewReader([]byte("invalid-archive")))
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("partial .previous was restored into dest: %v", err)
	}
	if _, err := os.Stat(prev); !os.IsNotExist(err) {
		t.Fatalf("partial .previous was not retired: %v", err)
	}
}

func TestClassifyRunningAppSessionPathAndTUNHelper(t *testing.T) {
	target := `C:\Users\Alice\AppData\Local\Programs\YouYu\YouYu.exe`
	records := []processRecord{
		{PID: 100, ParentPID: 1, SessionID: 1, HasSession: true, ImagePath: target},                                     // self
		{PID: 200, ParentPID: 1, SessionID: 1, HasSession: true, ImagePath: target},                                     // normal main
		{PID: 201, ParentPID: 200, SessionID: 1, HasSession: true, ImagePath: target, Elevated: true},                   // TUN helper child
		{PID: 202, ParentPID: 200, SessionID: 1, HasSession: true, AccessDenied: true},                                  // inaccessible TUN helper child
		{PID: 300, ParentPID: 1, SessionID: 2, HasSession: true, ImagePath: target},                                     // other session -> ignore
		{PID: 400, ParentPID: 1, SessionID: 1, HasSession: true, ImagePath: `D:\Portable\YouYu.exe`},                    // other path -> ignore
		{PID: 500, ParentPID: 1, SessionID: 2, HasSession: true, ImagePath: target, Elevated: true, AccessDenied: true}, // other session elevated -> ignore
	}
	got := classifyRunningApp(100, 1, target, records, nil)
	if len(got.NormalPIDs) != 1 || got.NormalPIDs[0] != 200 {
		t.Fatalf("unexpected normal PIDs: %+v", got)
	}
	if len(got.HelperPIDs) != 2 || got.HelperPIDs[0] != 201 || got.HelperPIDs[1] != 202 {
		t.Fatalf("expected both elevated children classified as helpers: %+v", got)
	}
	if got.StandaloneElevated {
		t.Fatalf("TUN helper children misclassified as standalone elevated: %+v", got)
	}

	// Standalone elevated YouYu.exe (not parented by normal main) must be flagged.
	withStandalone := append(records, processRecord{PID: 600, ParentPID: 999, SessionID: 1, HasSession: true, ImagePath: target, Elevated: true})
	got2 := classifyRunningApp(100, 1, target, withStandalone, nil)
	if !got2.StandaloneElevated {
		t.Fatalf("expected standalone elevated instance flagged: %+v", got2)
	}

	// AccessDenied YouYu.exe in another user session (HasSession=false) or during fresh install (target=="")
	// must NOT be misclassified as a standalone elevated instance blocking setup.
	otherUserDenied := []processRecord{
		{PID: 700, ParentPID: 1, HasSession: false, AccessDenied: true},
		{PID: 701, ParentPID: 1, SessionID: 1, HasSession: true, AccessDenied: true},
	}
	if gotFresh := classifyRunningApp(100, 1, "", otherUserDenied, nil); gotFresh.any() {
		t.Fatalf("fresh install misclassified AccessDenied process as running: %+v", gotFresh)
	}
	unknownSessionOnly := []processRecord{{PID: 700, ParentPID: 1, HasSession: false, AccessDenied: true}}
	if gotUnknown := classifyRunningApp(100, 1, target, unknownSessionOnly, nil); gotUnknown.any() {
		t.Fatalf("unknown-session AccessDenied process misclassified as standalone elevated: %+v", gotUnknown)
	}
	sameSessionDenied := []processRecord{{PID: 701, ParentPID: 1, SessionID: 1, HasSession: true, AccessDenied: true}}
	if gotSame := classifyRunningApp(100, 1, target, sameSessionDenied, nil); !gotSame.StandaloneElevated {
		t.Fatalf("same-session AccessDenied process with existing exe should be flagged: %+v", gotSame)
	}
}

func TestLegacyLoginTaskXMLAndIgnorableShellMeta(t *testing.T) {
	sid := "S-1-5-21-1000-2000-3000-1001"
	validXML := `<?xml version="1.0" encoding="UTF-16"?>
<Task><Principals><Principal><UserId>` + sid + `</UserId></Principal></Principals>
<Settings><Enabled>true</Enabled></Settings>
<Triggers><LogonTrigger><Enabled>true</Enabled><UserId>` + sid + `</UserId></LogonTrigger></Triggers>
<Actions><Exec><Command>"C:\Users\Alice\AppData\Local\Programs\YouYu\YouYu.exe"</Command><Arguments>--hidden</Arguments></Exec></Actions></Task>`
	if !isLegacyLoginTaskXML([]byte(validXML), sid) {
		t.Fatal("valid 1.x logon task XML rejected")
	}
	// UTF-16LE encoded XML (as emitted by schtasks /Query /XML).
	utf16Buf := []byte{0xff, 0xfe}
	for _, r := range validXML {
		utf16Buf = append(utf16Buf, byte(r), byte(r>>8))
	}
	if !isLegacyLoginTaskXML(utf16Buf, sid) {
		t.Fatal("UTF-16LE 1.x logon task XML rejected")
	}
	if isLegacyLoginTaskXML([]byte(validXML), "S-1-5-21-OTHER") {
		t.Fatal("other SID task accepted")
	}
	otherApp := bytes.ReplaceAll([]byte(validXML), []byte("YouYu.exe"), []byte("Other.exe"))
	if isLegacyLoginTaskXML(otherApp, sid) {
		t.Fatal("other app task accepted")
	}
	if !isIgnorableShellMeta("desktop.ini") || !isIgnorableShellMeta("Desktop.INI") || !isIgnorableShellMeta("Thumbs.db") {
		t.Fatal("expected shell metadata files to be ignored")
	}
	if isIgnorableShellMeta("unknown") || isIgnorableShellMeta("settings.json") {
		t.Fatal("ordinary file marked ignorable")
	}
}

func TestCloseRunningGracefulAndLegacyFallback(t *testing.T) {
	// 1. Modern v2.1.1+ instance honors --quit-for-setup and exits (with its TUN helper)
	//    during the grace window without invoking legacy WM_CLOSE/WM_QUIT fallback.
	t.Run("graceful-v2.1.1+", func(t *testing.T) {
		now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
		quitSent := false
		legacyCalled := false
		polls := 0
		err := closeRunningWithHooks(context.Background(), closeRunningHooks{
			now:   func() time.Time { return now },
			sleep: func(d time.Duration) { now = now.Add(d) },
			inspect: func() (runningAppSummary, error) {
				if !quitSent {
					return runningAppSummary{NormalPIDs: []uint32{101}, HelperPIDs: []uint32{202}}, nil
				}
				return runningAppSummary{}, nil
			},
			checkIdle: func() error {
				polls++
				if polls >= 2 {
					return nil
				}
				return errors.New("busy")
			},
			sendQuitSignal: func(context.Context) error {
				quitSent = true
				return nil
			},
			legacyFallback: func([]uint32) { legacyCalled = true },
			graceWait:      2500 * time.Millisecond,
			totalWait:      10 * time.Second,
			pollInterval:   150 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !quitSent || legacyCalled {
			t.Fatalf("quitSent=%v legacyCalled=%v, want true/false", quitSent, legacyCalled)
		}
	})

	// 2. Legacy <= v2.1.0 instance ignores --quit-for-setup; after graceWait,
	//    legacyFallback receives ONLY NormalPIDs (never elevated HelperPIDs) and closes cleanly.
	t.Run("legacy-fallback-normal-only", func(t *testing.T) {
		now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
		quitSent := false
		var fallbackPIDs []uint32
		helperExited := false
		err := closeRunningWithHooks(context.Background(), closeRunningHooks{
			now:   func() time.Time { return now },
			sleep: func(d time.Duration) { now = now.Add(d) },
			inspect: func() (runningAppSummary, error) {
				if len(fallbackPIDs) == 0 {
					return runningAppSummary{NormalPIDs: []uint32{301, 302}, HelperPIDs: []uint32{901}}, nil
				}
				if !helperExited {
					// Main processes exited after legacy fallback; TUN helper still winding down.
					return runningAppSummary{HelperPIDs: []uint32{901}}, nil
				}
				return runningAppSummary{}, nil
			},
			checkIdle: func() error {
				if len(fallbackPIDs) == 0 {
					return errors.New("legacy still running")
				}
				if !helperExited {
					helperExited = true
					return errors.New("helper still exiting")
				}
				return nil
			},
			sendQuitSignal: func(context.Context) error {
				quitSent = true
				return nil
			},
			legacyFallback: func(pids []uint32) {
				fallbackPIDs = append(fallbackPIDs, pids...)
			},
			graceWait:    2500 * time.Millisecond,
			totalWait:    10 * time.Second,
			pollInterval: 200 * time.Millisecond,
		})
		if err != nil {
			t.Fatalf("legacy fallback failed: %v", err)
		}
		if !quitSent {
			t.Fatal("expected primary --quit-for-setup attempted first")
		}
		if !slices.Equal(fallbackPIDs, []uint32{301, 302}) {
			t.Fatalf("legacyFallback got PIDs %v, want [301 302] (must exclude helper 901)", fallbackPIDs)
		}
	})

	// 3. Standalone elevated instance is rejected immediately without sending any signals.
	t.Run("standalone-elevated-rejected", func(t *testing.T) {
		called := false
		err := closeRunningWithHooks(context.Background(), closeRunningHooks{
			inspect: func() (runningAppSummary, error) {
				return runningAppSummary{StandaloneElevated: true}, nil
			},
			checkIdle:      func() error { return errors.New("busy") },
			sendQuitSignal: func(context.Context) error { called = true; return nil },
			legacyFallback: func([]uint32) { called = true },
		})
		if err == nil || called {
			t.Fatalf("expected immediate elevated error without signaling: err=%v called=%v", err, called)
		}
	})

	// 4. Unresponsive process times out after trying both graceful quit and legacy fallback.
	t.Run("timeout-after-fallback", func(t *testing.T) {
		now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
		fallbackCount := 0
		err := closeRunningWithHooks(context.Background(), closeRunningHooks{
			now:            func() time.Time { return now },
			sleep:          func(d time.Duration) { now = now.Add(d) },
			inspect:        func() (runningAppSummary, error) { return runningAppSummary{NormalPIDs: []uint32{401}}, nil },
			checkIdle:      func() error { return errors.New("still running") },
			sendQuitSignal: func(context.Context) error { return nil },
			legacyFallback: func([]uint32) { fallbackCount++ },
			graceWait:      1 * time.Second,
			totalWait:      3 * time.Second,
			pollInterval:   250 * time.Millisecond,
		})
		if err == nil || fallbackCount != 1 {
			t.Fatalf("expected timeout after single legacy fallback: err=%v fallbackCount=%d", err, fallbackCount)
		}
	})
}

func TestFormatCommittedUpdateErrorSurfacesConcreteCause(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want []string
	}{
		{
			name: "directory busy",
			err:  errors.New("安装目录被占用，请退出 YouYu 后重试"),
			want: []string{"安装目录被占用，请退出 YouYu 后重试", "请检查原版本或备份"},
		},
		{
			name: "shortcut registration",
			err:  errors.New("无法访问开始菜单快捷方式"),
			want: []string{"无法访问开始菜单快捷方式", "请检查原版本或备份"},
		},
		{
			name: "launch failure with manual relaunch",
			err:  errors.Join(errors.New("新版未完成启动"), errors.New("请手动启动原版本")),
			want: []string{"新版未完成启动", "请手动启动原版本", "请检查原版本或备份"},
		},
		{
			name: "raw os link error normalized",
			err:  &os.LinkError{Op: "rename", Old: `C:\Users\A\AppData\Local\Programs\YouYu`, New: `C:\Users\A\AppData\Local\Programs\.YouYu.previous`, Err: syscall.EACCES},
			want: []string{"安装目录被占用或无法访问", "请检查原版本或备份"},
		},
		{
			name: "raw registry errno normalized",
			err:  syscall.EACCES,
			want: []string{"快捷方式或系统注册更新失败", "请检查原版本或备份"},
		},
		{
			name: "nil fallback",
			err:  nil,
			want: []string{"新版启动失败，请检查原版本或备份"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatCommittedUpdateError(tc.err)
			for _, sub := range tc.want {
				if !strings.Contains(got, sub) {
					t.Fatalf("formatCommittedUpdateError(%v) = %q, missing %q", tc.err, got, sub)
				}
			}
			if strings.Contains(got, `C:\Users`) {
				t.Fatalf("formatCommittedUpdateError leaked raw path: %q", got)
			}
		})
	}
}
