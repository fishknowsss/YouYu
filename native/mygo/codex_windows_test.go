package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsCodexPackageEntry(t *testing.T) {
	const name = "OpenAI.Codex_1.0.0.0_x64__2p2nqsd0c76g0"
	const programs = `C:\Program Files`
	for root, accepted := range map[string]bool{
		programs + `\WindowsApps`: true, `D:\WindowsApps`: true, `C:\Users\demo\WindowsApps`: false,
		`\\remote\WindowsApps`: false, `C:\Temp`: false,
	} {
		if codexPackageDir(filepath.Join(root, name), programs, name) != accepted ||
			codexPackageDir(filepath.Join(root, name+"-copy"), programs, name) {
			t.Fatal(root)
		}
	}
	for attrs, want := range map[string]string{
		`Id="App" Executable="app\Codex.exe" EntryPoint="Windows.FullTrustApplication"`:                                    `app\Codex.exe`,
		`Id="App" Executable="app\ChatGPT.exe" uap10:RuntimeBehavior="packagedClassicApp" uap10:TrustLevel="mediumIL"`:     `app\ChatGPT.exe`,
		`Id="App" Executable="app\ChatGPT.exe" uap10:RuntimeBehavior="packagedClassicApp" uap10:TrustLevel="appContainer"`: "",
		`Id="App" Executable="app\..\app\Codex.exe" EntryPoint="Windows.FullTrustApplication"`:                             "",
		`Id="App" Executable="app\resources\codex.exe" EntryPoint="Windows.FullTrustApplication"`:                          "",
		`Id="Other" Executable="app\Codex.exe" EntryPoint="Windows.FullTrustApplication"`:                                  "",
	} {
		manifest := `<Package xmlns:uap10="http://schemas.microsoft.com/appx/manifest/uap/windows10/10"><Applications><Application ` + attrs + `/></Applications></Package>`
		if got := codexEntry(strings.NewReader(manifest)); got != want {
			t.Errorf("%s: got %q", attrs, got)
		}
	}
}

func TestWindowsCodexProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := prepareCodexLaunch(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled launch: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !isCodexDesktop(windows.CurrentProcess(), exe) || isCodexDesktop(windows.CurrentProcess(), exe+".other") {
		t.Fatal("unpackaged process identity mismatch")
	}
	t.Setenv("YOUYU_PRIVATE", "private")
	t.Setenv("HTTPS_PROXY", "old")
	cmd := codexCommand(exe, []string{"SystemRoot=" + os.Getenv("SystemRoot"), "https_proxy=old", "GOPROXY=https://modules.invalid", "YoUyu_Private=private", "ELECTRON_RUN_AS_NODE=1", "NODE_OPTIONS=old", "Demo=你好"}, "http://127.0.0.1:17890")
	seen := 0
	for _, pair := range cmd.Environ() {
		if strings.HasPrefix(strings.ToUpper(pair), "HTTPS_PROXY=") {
			if pair != "HTTPS_PROXY=http://127.0.0.1:17890" {
				t.Fatal("invalid Windows proxy override")
			}
			seen++
		}
	}
	if seen != 1 {
		t.Fatal("duplicate or missing proxy")
	}
	if len(cmd.Args) != 1 || cmd.Args[0] != exe || cmd.Dir != filepath.Dir(exe) {
		t.Fatal("unexpected desktop launch command")
	}
	cmd.Args = append(cmd.Args, "-test.run=^TestWindowsCodexChild$")
	cmd.Env = append(cmd.Env, "TEST_CODEX_ENV=1")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("HTTPS_PROXY") != "old" || os.Getenv("YOUYU_PRIVATE") != "private" {
		t.Fatal("parent environment changed")
	}
}

func TestWindowsCodexChild(t *testing.T) {
	if os.Getenv("TEST_CODEX_ENV") != "1" {
		return
	}
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "all_proxy"} {
		if os.Getenv(name) != "http://127.0.0.1:17890" {
			t.Error(name)
		}
	}
	for _, name := range []string{"YOUYU_PRIVATE", "ELECTRON_RUN_AS_NODE", "NODE_OPTIONS"} {
		if _, exists := os.LookupEnv(name); exists {
			t.Error(name)
		}
	}
	if os.Getenv("GOPROXY") != "https://modules.invalid" || os.Getenv("Demo") != "你好" || !strings.Contains(os.Getenv("NO_PROXY"), "127.0.0.1") {
		t.Fatal("invalid child environment")
	}
}
