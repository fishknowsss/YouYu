package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

// Set at link time from the repository version.
var productVersion string
var mihomoDigest string
var resourceDir, dataDir string
var verifyWindow bool
var service = &Business{}
var ConnectivityUpdated = mygo.NewEvent[biz.ConnectivityProgress]("youyu:connectivity")

type Business struct {
	mu            sync.Mutex
	closeMu       sync.Mutex
	engine        *biz.Service
	finishFixture func()
	closing       atomic.Bool
}

func (s *Business) start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	endpoint := ""
	var platform biz.PlatformAdapter
	finishFixture := func() {}
	if verifyWindow {
		ep, finish, err := verification.fixture()
		if err != nil {
			return err
		}
		endpoint = ep
		if !liveNetworkCheck {
			platform = verification.platform(resourceDir)
		}
		finishFixture = finish
	}
	var deviceKey func() string
	if !verifyWindow {
		deviceKey = legacyDeviceKey
	}
	engine, err := biz.NewService(biz.Options{
		Platform:     platform,
		DeviceKey:    deviceKey,
		ResourcesDir: resourceDir,
		MihomoSHA256: mihomoDigest,
		DataDir:      dataDir,
		AppVersion:   productVersion,
		Update:       updateState,
		OnSnapshot:   desktop.rememberTraySnapshot,
		OnConnectivity: func(ctx context.Context, progress biz.ConnectivityProgress) {
			w := mygo.CallerWindow(ctx)
			if w != nil && desktop.isMainWindow(w) && mygo.CallerPage(ctx) == w.Page() && ctx.Err() == nil {
				_ = ConnectivityUpdated.Emit(w, progress)
			}
		},
		Endpoint:   endpoint,
		TunnelCall: nativeTunnel,
	})
	if err != nil {
		finishFixture()
		return err
	}
	s.engine = engine
	s.finishFixture = finishFixture
	return nil
}

func (s *Business) call(ctx context.Context, method string, args json.RawMessage) (json.RawMessage, error) {
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	if engine == nil {
		return nil, errors.New("业务服务已关闭")
	}
	return engine.Dispatch(ctx, method, args)
}

func (s *Business) Invoke(ctx context.Context, method, arguments string) (string, error) {
	w := mygo.CallerWindow(ctx)
	if w == nil || !desktop.isMainWindow(w) || mygo.CallerPage(ctx) != w.Page() {
		return "", errors.New("没有业务操作权限")
	}
	if err := biz.ValidateWindowRequest(method, arguments); err != nil {
		return "", err
	}
	if method == "checkForUpdates" || method == "installUpdate" {
		if err := manageUpdate(ctx, method == "installUpdate"); err != nil {
			return "", err
		}
		method = "getSnapshot"
	}
	value, err := s.call(ctx, method, json.RawMessage(arguments))
	if err != nil {
		return "", err
	}
	if method == "exportDiagnostics" {
		var report struct {
			Text  string
			Count int
		}
		if err = json.Unmarshal(value, &report); err != nil {
			return "", err
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w, Title: "导出诊断日志", DefaultPath: "YouYu-诊断日志.txt"})
		if err != nil {
			return "", err
		}
		if path == "" {
			return `{"canceled":true,"exportedCount":0}`, nil
		}
		if err = os.WriteFile(path, []byte("\uFEFF"+report.Text), 0600); err != nil {
			return "", err
		}
		return fmt.Sprintf(`{"canceled":false,"exportedCount":%d}`, report.Count), nil
	}
	return string(value), nil
}

func (s *Business) close(repair bool) error {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.closing.Swap(true) {
		return nil
	}
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	if engine != nil {
		closeEngine := engine.Close
		if repair {
			closeEngine = engine.CloseForRepair
		}
		if err := closeEngine(); err != nil {
			s.closing.Store(false)
			return err
		}
	}
	s.mu.Lock()
	finish := s.finishFixture
	s.engine, s.finishFixture = nil, nil
	s.mu.Unlock()
	if finish != nil {
		finish()
	}
	return nil
}

func initProduct() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	resourceDir = filepath.Clean(filepath.Join(filepath.Dir(exe), "../Resources"))
	if runtime.GOOS == "windows" {
		resourceDir = filepath.Join(filepath.Dir(exe), "resources")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dataDir = filepath.Join(base, "YouYu", "v2")
	if verifyWindow {
		dataDir, err = os.MkdirTemp("", "youyu-window-")
		if err != nil {
			return err
		}
	}
	if !verifyWindow {
		dataDir, err = biz.PrepareProfile(context.Background(), filepath.Join(base, "YouYu"))
		if err != nil {
			return err
		}
	}
	if err = os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	mygo.App.SetPath(mygo.PathUserData, dataDir)
	mygo.App.SetPath(mygo.PathLogs, filepath.Join(dataDir, "logs"))
	mygo.SetFrontend(os.DirFS(filepath.Join(resourceDir, "web")))
	return service.start()
}

func positionFile(name string) string { return filepath.Join(dataDir, name) }
