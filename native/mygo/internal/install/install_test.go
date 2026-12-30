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
		t.Fatalf("BeforeInspect ran=%v rolledBack=%v, want both true: %v", ran, rolledBack, err)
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
	claimInstallFixture(t, dest)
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
	claimInstallFixture(t, prev)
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
	if err := p.Apply(t.Context(), bytes.NewReader([]byte("invalid-archive"))); err == nil {
		t.Fatal("invalid archive accepted")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("partial .previous was restored into dest: %v", err)
	}
	if _, err := os.Stat(prev); !os.IsNotExist(err) {
		t.Fatalf("partial .previous was not retired: %v", err)
	}
	saved := preservedFile(t, parent, ".YouYu.previous", "resources", "YouYu.json")
	if b, e := os.ReadFile(saved); e != nil || string(b) != meta {
		t.Fatal("lost partial backup on failed extraction", e)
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
	if !IsLegacyLoginTaskXML([]byte(validXML), sid) {
		t.Fatal("valid 1.x logon task XML rejected")
	}
	// UTF-16LE encoded XML (as emitted by schtasks /Query /XML).
	utf16Buf := []byte{0xff, 0xfe}
	for _, r := range validXML {
		utf16Buf = append(utf16Buf, byte(r), byte(r>>8))
	}
	if !IsLegacyLoginTaskXML(utf16Buf, sid) {
		t.Fatal("UTF-16LE 1.x logon task XML rejected")
	}
	if IsLegacyLoginTaskXML([]byte(validXML), "S-1-5-21-OTHER") {
		t.Fatal("other SID task accepted")
	}
	otherApp := bytes.ReplaceAll([]byte(validXML), []byte("YouYu.exe"), []byte("Other.exe"))
	if IsLegacyLoginTaskXML(otherApp, sid) {
		t.Fatal("other app task accepted")
	}
	shared := strings.Replace(validXML, "<Actions>", `<Actions><Exec><Command>C:\Tools\other.exe</Command></Exec>`, 1)
	if IsLegacyLoginTaskXML([]byte(shared), sid) {
		t.Fatal("uninstall would remove another program's action")
	}
	if !isIgnorableShellMeta("desktop.ini") || !isIgnorableShellMeta("Desktop.INI") || !isIgnorableShellMeta("Thumbs.db") {
		t.Fatal("expected shell metadata files to be ignored")
	}
	if isIgnorableShellMeta("unknown") || isIgnorableShellMeta("settings.json") {
		t.Fatal("ordinary file marked ignorable")
	}
}

func TestCloseRunningGracefulAndLegacyFallback(t *testing.T) {
	t.Run("slow modern shutdown keeps message loop", func(t *testing.T) {
		start := time.Now()
		now := start
		busy := errors.New("browser draining")
		err := closeRunningWithHooks(context.Background(), closeRunningHooks{
			installedVersion: "2.4.11",
			now:              func() time.Time { return now },
			sleep:            func(d time.Duration) { now = now.Add(d) },
			inspect:          func() (runningAppSummary, error) { return runningAppSummary{NormalPIDs: []uint32{101}}, nil },
			sendQuitSignal:   func(context.Context) error { return nil },
			legacyFallback:   func([]uint32) { t.Fatal("unexpected WM_QUIT during shutdown") },
			checkIdle: func() error {
				if now.Sub(start) < 6*time.Second {
					return busy
				}
				return nil
			},
		})
		if err != nil || now.Sub(start) < 6*time.Second {
			t.Fatal("did not finish orderly shutdown", err)
		}
	})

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

	// 5. Pre-existing ExitProcess-deadlocked zombies are reaped before spawning
	//    --quit-for-setup so legacy <= v2.1.0 binaries are never launched into an empty lock.
	t.Run("preexisting-zombies-reaped-before-signal", func(t *testing.T) {
		zombiesAlive := true
		signalCalled := false
		legacyCalled := false
		err := closeRunningWithHooks(context.Background(), closeRunningHooks{
			inspect: func() (runningAppSummary, error) {
				if zombiesAlive {
					return runningAppSummary{NormalPIDs: []uint32{501, 502}}, nil
				}
				return runningAppSummary{}, nil
			},
			checkIdle: func() error {
				if zombiesAlive {
					return errors.New("zombies")
				}
				return nil
			},
			reapDeadlocked: func(pids []uint32, initial bool) int {
				if initial && slices.Equal(pids, []uint32{501, 502}) {
					zombiesAlive = false
					return 2
				}
				return 0
			},
			sendQuitSignal: func(context.Context) error { signalCalled = true; return nil },
			legacyFallback: func([]uint32) { legacyCalled = true },
		})
		if err != nil || signalCalled || legacyCalled {
			t.Fatalf("err=%v signalCalled=%v legacyCalled=%v, want nil/false/false", err, signalCalled, legacyCalled)
		}
	})

	// 6. Legacy process that deadlocks in ExitProcess after receiving WM_QUIT is reaped during polling.
	t.Run("legacy-exit-deadlock-reaped-in-poll", func(t *testing.T) {
		now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
		stage := "running"
		err := closeRunningWithHooks(context.Background(), closeRunningHooks{
			now:   func() time.Time { return now },
			sleep: func(d time.Duration) { now = now.Add(d) },
			inspect: func() (runningAppSummary, error) {
				if stage == "exited" {
					return runningAppSummary{}, nil
				}
				return runningAppSummary{NormalPIDs: []uint32{601}}, nil
			},
			checkIdle: func() error {
				if stage == "exited" {
					return nil
				}
				return errors.New("still alive")
			},
			sendQuitSignal: func(context.Context) error { return nil },
			legacyFallback: func(pids []uint32) {
				if slices.Equal(pids, []uint32{601}) {
					stage = "deadlocked"
				}
			},
			reapDeadlocked: func(pids []uint32, initial bool) int {
				if !initial && stage == "deadlocked" && slices.Equal(pids, []uint32{601}) {
					stage = "exited"
					return 1
				}
				return 0
			},
			graceWait:    500 * time.Millisecond,
			totalWait:    5 * time.Second,
			pollInterval: 100 * time.Millisecond,
		})
		if err != nil || stage != "exited" {
			t.Fatalf("err=%v stage=%q, want nil/exited", err, stage)
		}
	})
}

func TestIsDeadlockedExitCandidate(t *testing.T) {
	if !isDeadlockedExitCandidate(true, 0, 1) {
		t.Fatal("alive 1-thread process with exitCode 0 must be detected")
	}
	if !isDeadlockedExitCandidate(true, 2, 1) {
		t.Fatal("alive 1-thread process with non-zero exitCode must be detected")
	}
	if isDeadlockedExitCandidate(true, winStillActive, 1) {
		t.Fatal("STILL_ACTIVE process must never be treated as deadlocked")
	}
	if isDeadlockedExitCandidate(true, 0, 2) {
		t.Fatal("multi-thread process must never be treated as deadlocked")
	}
	if isDeadlockedExitCandidate(false, 0, 1) {
		t.Fatal("already-exited process must not match")
	}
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

func TestCollectDescendantPIDsWalksFullTree(t *testing.T) {
	nodes := []procNode{
		{PID: 100, ParentPID: 1, ExeName: "YouYu.exe"},
		{PID: 200, ParentPID: 100, ExeName: "msedgewebview2.exe"},  // browser child
		{PID: 201, ParentPID: 200, ExeName: "msedgewebview2.exe"},  // GPU grandchild
		{PID: 202, ParentPID: 200, ExeName: "msedgewebview2.exe"},  // crashpad grandchild
		{PID: 203, ParentPID: 201, ExeName: "msedgewebview2.exe"},  // great-grandchild
		{PID: 250, ParentPID: 100, ExeName: "mihomo.exe"},          // proxy core child
		{PID: 300, ParentPID: 100, ExeName: "YouYu-2.2.1-x64.exe"}, // self updater (excluded)
		{PID: 301, ParentPID: 300, ExeName: "msedgewebview2.exe"},  // child of self (excluded)
		{PID: 400, ParentPID: 999, ExeName: "msedgewebview2.exe"},  // unrelated browser
		{PID: 500, ParentPID: 501, ExeName: "cycleA.exe"},          // cycle outside root
		{PID: 501, ParentPID: 500, ExeName: "cycleB.exe"},          // cycle outside root
	}

	all := collectDescendantPIDs(100, 300, nodes, nil)
	wantAll := []uint32{200, 250, 201, 202, 203}
	if !slices.Equal(all, wantAll) {
		t.Fatalf("collectDescendantPIDs(all) = %v, want %v", all, wantAll)
	}

	webOnly := collectDescendantPIDs(100, 300, nodes, isWebViewExeName)
	wantWeb := []uint32{200, 201, 202, 203}
	if !slices.Equal(webOnly, wantWeb) {
		t.Fatalf("collectDescendantPIDs(webview) = %v, want %v", webOnly, wantWeb)
	}

	if got := collectDescendantPIDs(0, 300, nodes, nil); len(got) != 0 {
		t.Fatalf("expected empty for zero root, got %v", got)
	}
}

func TestFormatLockingProcessNamesAndMessage(t *testing.T) {
	got := describeDirLockErrorMessage("默认占用提示", []string{
		`C:\Program Files (x86)\Microsoft\EdgeWebView\msedgewebview2.exe`,
		"msedgewebview2.exe",
		"mihomo.exe",
		"explorer.exe",
		"powershell.exe",
	})
	want := "安装目录正被占用（WebView2 窗口进程、YouYu 代理内核、文件资源管理器 等），请关闭相关程序后重试"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if fallback := describeDirLockErrorMessage("默认占用提示", nil); fallback != "默认占用提示" {
		t.Fatalf("empty names should return fallback, got %q", fallback)
	}
}

func TestStaleArtifactFiltersAndCleanups(t *testing.T) {
	for _, owned := range []string{".YouYu.previous", ".YouYu-legacy-123456789", ".youyu-998877", ".youyu-uninstall-42"} {
		if !isOwnedStagingArtifact(owned, "") {
			t.Fatalf("expected %q to be classified as owned staging artifact", owned)
		}
	}
	if isOwnedStagingArtifact(".youyu-uninstall-42", ".youyu-uninstall-42") {
		t.Fatal("excluded active staging dir must not match")
	}
	for _, keep := range []string{"YouYu", ".YouYu-legacy-abc", ".youyu-", ".youyu-stale", ".youyu-personal", ".youyu-4294967296", ".youyu-uninstall-01", "OtherApp", ".git"} {
		if isOwnedStagingArtifact(keep, "") {
			t.Fatalf("unexpected match for unrelated dir %q", keep)
		}
	}
	if !isOwnedUpdateTempDir("YouYu-update-12345") || isOwnedUpdateTempDir("YouYu-update-") || isOwnedUpdateTempDir("other-123") {
		t.Fatal("unexpected isOwnedUpdateTempDir result")
	}

	parent := t.TempDir()
	for _, name := range []string{"YouYu", "OtherApp", ".YouYu.previous", ".YouYu-legacy-12345", ".youyu-56", ".youyu-57", ".youyu-stale"} {
		if err := os.MkdirAll(filepath.Join(parent, name), 0o700); err != nil {
			t.Fatal(err)
		}
		ownCleanupFixture(t, filepath.Join(parent, name))
	}
	cleanStaleStagingDirs(parent, ".youyu-56")
	for _, removed := range []string{".YouYu.previous", ".YouYu-legacy-12345", ".youyu-57"} {
		if _, err := os.Stat(filepath.Join(parent, removed)); !os.IsNotExist(err) {
			t.Fatalf("expected stale dir %s removed, err=%v", removed, err)
		}
	}
	for _, kept := range []string{"YouYu", "OtherApp", ".youyu-56", ".youyu-stale"} {
		if _, err := os.Stat(filepath.Join(parent, kept)); err != nil {
			t.Fatalf("expected dir %s preserved, err=%v", kept, err)
		}
	}

	gotParent := parentWorkDirForExe(filepath.Join(parent, "YouYu", "YouYu.exe"))
	if gotParent != parent {
		t.Fatalf("parentWorkDirForExe = %q, want %q", gotParent, parent)
	}
}

func TestDialogLayoutHitTestAnimationAndGeometry(t *testing.T) {
	for _, dpi := range []uint32{96, 120, 144, 192} {
		l := computeDialogLayout(dpi)
		if l.Card.X+l.Card.W > l.Client.W || l.Card.Y+l.Card.H > l.Footer.Y {
			t.Fatalf("dpi=%d card overlaps client/footer: card=%+v footer=%+v client=%+v", dpi, l.Card, l.Footer, l.Client)
		}
		if l.SecondaryBtn.X+l.SecondaryBtn.W >= l.PrimaryBtn.X {
			t.Fatalf("dpi=%d footer buttons overlap: sec=%+v pri=%+v", dpi, l.SecondaryBtn, l.PrimaryBtn)
		}
		if l.PrimaryBtn.X+l.PrimaryBtn.W > l.Client.W || l.PrimaryBtn.Y+l.PrimaryBtn.H > l.Client.H {
			t.Fatalf("dpi=%d primary button clipped: %+v client=%+v", dpi, l.PrimaryBtn, l.Client)
		}

		st := dialogHitState{Phase: phaseReady, ShowCheck: true, SecondaryEnabled: true, PrimaryEnabled: true}
		if got := hitTestDialog(l, st, l.PrimaryBtn.X+5, l.PrimaryBtn.Y+5); got != hitPrimary {
			t.Fatalf("dpi=%d expected hitPrimary, got %v", dpi, got)
		}
		if got := hitTestDialog(l, st, l.SecondaryBtn.X+5, l.SecondaryBtn.Y+5); got != hitSecondary {
			t.Fatalf("dpi=%d expected hitSecondary, got %v", dpi, got)
		}
		if got := hitTestDialog(l, st, l.CheckRow.X+5, l.CheckRow.Y+5); got != hitCheck {
			t.Fatalf("dpi=%d expected hitCheck, got %v", dpi, got)
		}
		runningSt := dialogHitState{Phase: phaseRunning, ShowCheck: true, SecondaryEnabled: false, PrimaryEnabled: false}
		if got := hitTestDialog(l, runningSt, l.PrimaryBtn.X+5, l.PrimaryBtn.Y+5); got != hitNone {
			t.Fatalf("dpi=%d expected hitNone while running, got %v", dpi, got)
		}
	}

	// Tab focus cycle forward and backward
	st := dialogHitState{Phase: phaseReady, ShowCheck: true, SecondaryEnabled: true, PrimaryEnabled: true}
	if got := nextFocusTarget(hitNone, st, false); got != hitCheck {
		t.Fatalf("first tab focus = %v, want hitCheck", got)
	}
	if got := nextFocusTarget(hitCheck, st, false); got != hitSecondary {
		t.Fatalf("second tab focus = %v, want hitSecondary", got)
	}
	if got := nextFocusTarget(hitSecondary, st, false); got != hitPrimary {
		t.Fatalf("third tab focus = %v, want hitPrimary", got)
	}
	if got := nextFocusTarget(hitCheck, st, true); got != hitPrimary {
		t.Fatalf("reverse tab from hitCheck = %v, want hitPrimary", got)
	}

	// Progress smoothing approaches target monotonically and advances shimmer
	disp, shim, active := stepProgressAnimation(10, 60, -0.35, true)
	if !active || disp <= 10 || disp >= 60 || shim <= -0.35 {
		t.Fatalf("unexpected running step: disp=%v shim=%v active=%v", disp, shim, active)
	}
	dispDone, _, activeDone := stepProgressAnimation(99.9, 100, 0.2, false)
	if activeDone || dispDone != 100 {
		t.Fatalf("expected done snap to 100: disp=%v active=%v", dispDone, activeDone)
	}

	// Rounded rectangle Bezier geometry and pill degeneracy
	for _, r := range []int32{1, 5, 12, 99} {
		pts, types := roundedRectPathPoints(10, 20, 100, 10, r)
		if len(pts) < 13 || len(pts) != len(types) {
			t.Fatalf("radius=%d invalid path len pts=%d types=%d", r, len(pts), len(types))
		}
		if types[0] != 0 || (types[len(types)-1]&0x80) == 0 {
			t.Fatalf("radius=%d invalid start/close types: %v", r, types)
		}
	}
	chkPts, chkTypes := checkmarkPolygon(uiRect{X: 0, Y: 0, W: 18, H: 18})
	if len(chkPts) != 6 || len(chkTypes) != 6 {
		t.Fatalf("unexpected checkmark polygon len=%d", len(chkPts))
	}

	// Brand purple progress palette (never default Windows green) in both Light & Dark modes
	for _, dark := range []bool{false, true} {
		pal := paletteForMode(dark)
		if !(pal.ProgStart.B > pal.ProgStart.G && pal.ProgStart.R > pal.ProgStart.G) {
			t.Fatalf("dark=%v ProgStart %+v is not brand purple", dark, pal.ProgStart)
		}
	}
}
