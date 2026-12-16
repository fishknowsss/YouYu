package main

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/tunwin"
	"golang.org/x/sys/windows"
)

func TestWindowsDesktopEntry(t *testing.T) {
	// Exercise the launcher's actual token without starting a GUI or requesting UAC.
	for _, args := range [][]string{nil, {"--mygo-opened-at-login"}, {"--hidden"}} {
		if runPlatformHelper(args) {
			t.Fatalf("desktop launch intercepted for %v", args)
		}
	}
	if !runPlatformHelper([]string{tunwin.Argument}) {
		t.Fatal("malformed tunnel invocation reached the desktop")
	}
	if verification.parse == nil && runPlatformHelper([]string{install.AcceptArgument}) != windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("installation handoff must use a standard token")
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		if err := checkUpdateInstall(); err == nil || !strings.Contains(err.Error(), "普通权限") {
			t.Fatal("missing per-user update guidance", err)
		}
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
	if err != nil || !legacyLoginTask(data, sid) {
		t.Fatal("missed 1.x login task", err)
	}
	for _, other := range []string{
		strings.Replace(task, ">true<", ">false<", 1),
		strings.Replace(task, sid, "S-1-5-18", 1),
		strings.Replace(task, "YouYu.exe", "custom.exe", 1),
		strings.Replace(task, "--hidden", "--hidden --other", 1),
		strings.ReplaceAll(task, "LogonTrigger", "TimeTrigger"),
	} {
		if legacyLoginTask([]byte(other), sid) {
			t.Error("misidentified foreign or disabled task")
		}
	}
}
