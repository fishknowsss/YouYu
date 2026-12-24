package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

static int yyCodexRunning(void) {
	@autoreleasepool {
		return [NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.openai.codex"].count > 0;
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

func prepareCodexLaunch(ctx context.Context) (func(string) error, error) {
	if os.Geteuid() == 0 {
		return nil, errors.New("请用普通用户权限运行 YouYu 后再打开 Codex")
	}
	if C.yyCodexRunning() != 0 {
		return nil, errCodexRunning
	}
	dirs := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		dirs = append(dirs, filepath.Join(home, "Applications"))
	}
	for _, dir := range dirs {
		for _, name := range []string{"ChatGPT.app", "Codex.app"} {
			path := filepath.Join(dir, name)
			info, err := os.Lstat(path)
			if err != nil || !info.IsDir() {
				continue
			}
			const requirement = `-R=anchor apple generic and identifier "com.openai.codex" and certificate leaf[subject.OU] = "2DC432GLL2"`
			if exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", requirement, path).Run() != nil {
				continue
			}
			return func(proxyURL string) error {
				if C.yyCodexRunning() != 0 {
					return errCodexRunning
				}
				args := []string{"-a", path}
				for _, pair := range codexProxyEnv(proxyURL) {
					args = append(args, "--env", pair)
				}
				if exec.CommandContext(ctx, "/usr/bin/open", args...).Run() != nil {
					return errors.New("无法启动 Codex，请检查桌面端是否可用")
				}
				return nil
			}, nil
		}
	}
	return nil, errCodexMissing
}
