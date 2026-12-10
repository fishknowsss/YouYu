package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/experiments/mygo-smoke/kernel"
)

// Core is a separate development API. The regular React preview keeps its mock
// business snapshot until the complete YouYuApi business adapter is ready.
type Core struct {
	runtime     *kernel.Runtime
	relaunch    atomic.Bool
	quitPending atomic.Bool
	quitReady   atomic.Bool
}

var core = &Core{}

func (c *Core) beforeQuit(e *mygo.QuitEvent) bool {
	if (c.runtime == nil && productVersion == "") || c.quitReady.Load() {
		return true
	}
	e.PreventDefault()
	if c.quitPending.Swap(true) {
		return false
	}
	go func() {
		var err error
		if productVersion != "" {
			err = service.close()
		} else {
			err = c.runtime.Close()
		}
		if err != nil {
			log.Printf("core exit cleanup: %v", err)
			c.quitPending.Store(false)
			return
		}
		c.quitReady.Store(true)
		if c.relaunch.Load() {
			mygo.App.Relaunch()
		} else {
			mygo.App.Quit()
		}
	}()
	return false
}

type CoreInput struct {
	Settings kernel.Settings `json:"settings"`
	Name     string          `json:"name"`
	Mode     string          `json:"mode"`
}

func (c *Core) Invoke(ctx context.Context, op string, input CoreInput) (kernel.Snapshot, error) {
	w := mygo.CallerWindow(ctx)
	if w == nil || desktop.roles[w] != "main" || mygo.CallerPage(ctx) != w.Page() {
		return kernel.Snapshot{}, errors.New("core permission denied")
	}
	if c.runtime == nil {
		return kernel.Snapshot{}, errors.New("core runtime is not initialized")
	}
	switch op {
	case "snapshot":
		return c.runtime.Snapshot(), nil
	case "saveSettings":
		return c.runtime.SaveSettings(input.Settings)
	case "start":
		return c.runtime.Start(ctx)
	case "stop":
		return c.runtime.Stop()
	case "selectNode":
		return c.runtime.SelectNode(ctx, input.Name)
	case "setMode":
		return c.runtime.SetMode(ctx, input.Mode)
	}
	return kernel.Snapshot{}, errors.New("unknown core operation")
}

func developmentCoreOptions(workDir string) (kernel.Options, error) {
	here, err := os.Getwd()
	if err != nil {
		return kernel.Options{}, err
	}
	if runtime.GOOS == "windows" {
		var manifest struct {
			Version string `json:"version"`
			Binary  struct {
				SHA256 string `json:"sha256"`
			} `json:"binary"`
		}
		data, err := os.ReadFile(filepath.Join(here, "../../resources/mihomo/win-x64/manifest.json"))
		if err != nil {
			return kernel.Options{}, err
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			return kernel.Options{}, err
		}
		return kernel.Options{Binary: filepath.Join(here, "../../resources/mihomo/win-x64/mihomo.exe"), BinarySHA256: manifest.Binary.SHA256, Version: manifest.Version, WorkDir: workDir, ConfigBuilder: kernel.TypeScriptConfigBuilder(here)}, nil
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return kernel.Options{}, errors.New("development core supports Windows x64 and macOS arm64")
	}
	var manifest struct {
		Version      string `json:"version"`
		BinarySHA256 string `json:"binarySha256"`
	}
	data, err := os.ReadFile(filepath.Join(here, ".cache/runtime/verified.json"))
	if err != nil {
		return kernel.Options{}, errors.New("run npm run core:prepare before using the real core")
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return kernel.Options{}, err
	}
	return kernel.Options{Binary: filepath.Join(here, ".cache/runtime/mihomo"), BinarySHA256: manifest.BinarySHA256, Version: manifest.Version, WorkDir: workDir, ConfigBuilder: kernel.TypeScriptConfigBuilder(here)}, nil
}
