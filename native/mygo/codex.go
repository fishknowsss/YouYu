package main

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

var openingCodex atomic.Bool
var errCodexRunning = errors.New("请先完全退出 Codex 或新版 ChatGPT，再从这里打开")
var errCodexMissing = errors.New("未找到可验证的 Codex 桌面端，请检查安装")

func codexProxyEnv(proxyURL string) []string {
	const local = "localhost,127.0.0.1,::1,[::1],.localhost,.local,.lan"
	return []string{
		"HTTP_PROXY=" + proxyURL, "HTTPS_PROXY=" + proxyURL, "ALL_PROXY=" + proxyURL,
		"http_proxy=" + proxyURL, "https_proxy=" + proxyURL, "all_proxy=" + proxyURL,
		"NO_PROXY=" + local, "no_proxy=" + local,
	}
}

func openCodexFromTray() {
	if verifyWindow || !openingCodex.CompareAndSwap(false, true) {
		return
	}
	defer openingCodex.Store(false)
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type: mygo.MessageInfo, Title: "YouYu", Message: "通过当前代理打开 Codex？",
		Detail:  "仅为这次启动的桌面端及其子进程设置代理，不修改配置文件。请保持 YouYu 连接，更换端口后需重新打开。",
		Buttons: []string{"打开", "取消"}, DefaultButton: 0, CancelButton: 1,
	})
	if err != nil || answer.Button != 0 || core.quitPending.Load() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	launch, err := prepareCodexLaunch(ctx)
	if err == nil {
		service.mu.Lock()
		engine := service.engine
		service.mu.Unlock()
		if engine == nil || core.quitPending.Load() {
			return
		}
		err = engine.LaunchWithProxy(launch)
	}
	if err != nil {
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Type: mygo.MessageWarning, Title: "YouYu", Message: err.Error(), Buttons: []string{"好"},
		})
	}
}
