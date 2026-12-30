package main

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/tunwin"
)

func TestWindowsDesktopEntry(t *testing.T) {
	// Exercise the launcher's actual token without starting a GUI or requesting UAC.
	for _, args := range [][]string{nil, {"--mygo-opened-at-login"}, {"--hidden"}, {install.AcceptArgument}} {
		if runPlatformHelper(args) {
			t.Fatalf("desktop launch intercepted for %v", args)
		}
	}
	if !runPlatformHelper([]string{tunwin.Argument}) {
		t.Fatal("malformed tunnel invocation reached the desktop")
	}
}

func TestPreviousLoginOwner(t *testing.T) {
	exe := `C:\新位置\YouYu.exe`
	for _, c := range []struct{ command, want string }{
		{`"C:\新位置\YouYu.exe" --mygo-opened-at-login`, ""},
		{`"C:\Program Files\YouYu\YouYu.exe" --hidden`, oldLoginMessage},
		{`"C:\旧位置\YouYu.exe" --startup`, oldLoginMessage},
		{`"C:\旧位置\YouYu.exe" --mygo-opened-at-login`, unknownLoginMessage},
		{`"C:\新位置\YouYu.exe" --hidden --extra`, unknownLoginMessage},
		{`"C:\其他\helper.exe" --startup`, unknownLoginMessage},
	} {
		if got := loginOwnerConflict(c.command, exe); got != c.want {
			t.Errorf("%q got %q", c.command, got)
		}
	}
}

func TestPreviousLogonTask(t *testing.T) {
	const sid = "S-1-5-21-123-456-789-1001"
	task := `<?xml version="1.0" encoding="UTF-16"?><Task xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
<Principals><Principal><UserId>` + sid + `</UserId></Principal></Principals>
<Triggers><LogonTrigger><Enabled>true</Enabled></LogonTrigger></Triggers>
<Settings><Enabled>true</Enabled></Settings>
<Actions><Exec><Command>"C:\旧位置\YouYu.exe"</Command><Arguments>--hidden</Arguments></Exec></Actions></Task>`
	data, err := binary.Append(nil, binary.LittleEndian, utf16.Encode([]rune("\ufeff"+task)))
	if err != nil || !install.IsLegacyLoginTaskXML(data, sid) {
		t.Fatal("missed 1.x login task", err)
	}
	for _, other := range []string{
		strings.Replace(task, ">true<", ">false<", 1),
		strings.Replace(task, sid, "S-1-5-18", 1),
		strings.Replace(task, "YouYu.exe", "custom.exe", 1),
		strings.Replace(task, "--hidden", "--hidden --other", 1),
		strings.ReplaceAll(task, "LogonTrigger", "TimeTrigger"),
		strings.Replace(task, "</Actions>", `<ComHandler><ClassId>other</ClassId></ComHandler></Actions>`, 1),
		strings.Replace(task, "<Triggers>", "<Triggers><TimeTrigger/>", 1),
	} {
		if install.IsLegacyLoginTaskXML([]byte(other), sid) {
			t.Error("misidentified foreign or disabled task")
		}
	}
}

func TestLegacyLoginTaskNames(t *testing.T) {
	got := legacyLoginTaskNames("S-1-5-21-test")
	if len(got) != 2 || got[0] != "YouYu-Startup-S-1-5-21-test" || got[1] != "YouYu" {
		t.Fatal(got)
	}
}

func TestApplyWindowsLoginItemChange(t *testing.T) {
	cases := []struct {
		name             string
		wanted           bool
		conflict         string
		cleanMsg         string
		clearOnClean     bool
		setErr           error
		wantMsg          string
		wantChecks       int
		wantCleans       int
		wantEnabled      int
		wantDisabled     int
	}{
		{
			name: "enable over legacy", wanted: true, conflict: oldLoginMessage, clearOnClean: true,
			wantChecks: 2, wantCleans: 1, wantEnabled: 1,
		},
		{
			name: "enable legacy cleanup failed", wanted: true, conflict: oldLoginMessage, cleanMsg: "cleanup failed",
			wantMsg: "cleanup failed", wantChecks: 1, wantCleans: 1,
		},
		{
			name: "enable unknown owner", wanted: true, conflict: unknownLoginMessage,
			wantMsg: unknownLoginMessage, wantChecks: 1,
		},
		{
			name: "disable unknown owner", wanted: false, conflict: unknownLoginMessage,
			wantMsg: unknownLoginMessage, wantChecks: 1,
		},
		{
			name: "disable owned v2", wanted: false,
			wantChecks: 1, wantCleans: 1, wantDisabled: 1,
		},
		{
			name: "disable legacy only", wanted: false, conflict: oldLoginMessage, setErr: errors.New("should not run"),
			wantChecks: 1, wantCleans: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var checks, cleans, enabled, disabled int
			conflict := tc.conflict
			msg := applyWindowsLoginItemChange(
				tc.wanted,
				func(bool) string {
					checks++
					return conflict
				},
				func() string {
					cleans++
					if tc.clearOnClean {
						conflict = ""
					}
					return tc.cleanMsg
				},
				func(want bool) error {
					if want {
						enabled++
					} else {
						disabled++
					}
					return tc.setErr
				},
			)
			if msg != tc.wantMsg || checks != tc.wantChecks || cleans != tc.wantCleans || enabled != tc.wantEnabled || disabled != tc.wantDisabled {
				t.Fatalf("got msg=%q checks=%d cleans=%d enabled=%d disabled=%d", msg, checks, cleans, enabled, disabled)
			}
		})
	}
}
