package main

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type desktopUpdateState struct {
	CurrentVersion   string  `json:"currentVersion"`
	BuildChannel     string  `json:"buildChannel"`
	UpdateChannel    string  `json:"updateChannel"`
	Status           string  `json:"status"`
	Message          string  `json:"message,omitempty"`
	AvailableVersion string  `json:"availableVersion,omitempty"`
	CheckedAt        string  `json:"checkedAt,omitempty"`
	Transferred      int64   `json:"transferredBytes,omitempty"`
	Total            int64   `json:"totalBytes,omitempty"`
	Percent          float64 `json:"percent,omitempty"`
}

var updateChanged = make(chan struct{}, 1)
var updateEvent = mygo.NewEvent[desktopUpdateState]("youyu:update")

var updates struct {
	op           sync.Mutex
	mu           sync.Mutex
	lastProgress time.Time
	state        desktopUpdateState
}

func updateState() desktopUpdateState {
	updates.mu.Lock()
	defer updates.mu.Unlock()
	v := updates.state
	if v.Status == "" {
		v.Status = "idle"
	}
	v.CurrentVersion, v.BuildChannel, v.UpdateChannel = productVersion, "standard", biz.UpdateChannel()
	return v
}
func setUpdate(state desktopUpdateState) {
	updates.mu.Lock()
	progress := state.Status == "downloading" && updates.state.Status == state.Status
	updates.state = state
	now := time.Now()
	notify := !progress || now.Sub(updates.lastProgress) >= 100*time.Millisecond
	if notify {
		updates.lastProgress = now
	}
	updates.mu.Unlock()
	if notify {
		select {
		case updateChanged <- struct{}{}:
		default:
		}
	}
}
func manageUpdate(ctx context.Context, install bool) error {
	updates.op.Lock()
	defer updates.op.Unlock()
	previous := updateState()
	state := desktopUpdateState{Status: "checking", CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	setUpdate(state)
	if !mygo.Updater.Enabled() {
		state.Status, state.Message = "not-available", "此本机版本使用手动更新"
		setUpdate(state)
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	next, err := mygo.Updater.Check(bounded)
	if err != nil {
		state.Status, state.Message = "failed", "无法连接更新服务"
		setUpdate(state)
		return nil
	}
	if next == nil {
		state.Status, state.Message = "not-available", "已是最新版本"
		setUpdate(state)
		return nil
	}
	state.Status, state.AvailableVersion = "available", next.Version
	setUpdate(state)
	if !install || previous.AvailableVersion != next.Version {
		return nil
	}
	state.Status = "downloading"
	setUpdate(state)
	target, _ := json.Marshal([]string{next.Version})
	if _, err = service.call(bounded, "prepareUpdate", target); err != nil {
		state.Status, state.Message = "failed", "清理网络设置失败"
		setUpdate(state)
		return err
	}
	err = next.Install(bounded, func(n, total int64) {
		state.Transferred, state.Total = n, total
		if total > 0 {
			state.Percent = float64(n) * 100 / float64(total)
		}
		setUpdate(state)
	})
	if err != nil {
		_, recoverErr := service.call(context.Background(), "cancelUpdate", json.RawMessage("[]"))
		state.Status, state.Message = "failed", "更新校验或安装失败，当前版本已保留"
		setUpdate(state)
		return errors.Join(errors.New(state.Message), recoverErr)
	}
	state.Status = "installing"
	setUpdate(state)
	core.relaunch.Store(true)
	mygo.App.Quit()
	return nil
}
func withUpdateState(raw json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) == nil && fields["traffic"] != nil {
		fields["update"], _ = json.Marshal(updateState())
		if data, err := json.Marshal(fields); err == nil {
			return data
		}
	}
	return raw
}
