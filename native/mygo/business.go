package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

// Set at link time from the repository version.
var productVersion string
var mihomoDigest string
var resourceDir, dataDir string
var verifyWindow bool
var recoveryFixture string
var service = &Business{}
var serviceExited = mygo.NewEvent[string]("youyu:serviceExit")

type Business struct {
	mu            sync.Mutex
	closeMu       sync.Mutex
	engine        *biz.Service
	finishFixture func()
	unavailable   chan struct{}
	closing       atomic.Bool
}

func (s *Business) start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	endpoint := ""
	finishFixture := func() {}
	if verifyWindow {
		ep, finish, err := verification.fixture()
		if err != nil {
			return err
		}
		endpoint = ep
		finishFixture = finish
	}
	var deviceKey func() string
	if !verifyWindow {
		deviceKey = legacyDeviceKey
	}
	engine, err := biz.NewService(biz.Options{
		DeviceKey:    deviceKey,
		ResourcesDir: resourceDir,
		MihomoSHA256: mihomoDigest,
		DataDir:      dataDir,
		AppVersion:   productVersion,
		Endpoint:     endpoint,
		TunnelCall:   nativeTunnel,
	})
	if err != nil {
		finishFixture()
		return err
	}
	s.engine = engine
	s.finishFixture = finishFixture
	s.unavailable = make(chan struct{})
	if recoveryFixture == "1" {
		s.armRecoveryFixtureLocked()
	}
	return nil
}

func (s *Business) markUnavailable() {
	s.mu.Lock()
	if s.unavailable != nil {
		select {
		case <-s.unavailable:
		default:
			close(s.unavailable)
		}
	}
	s.mu.Unlock()
}

func (s *Business) armRecoveryFixtureLocked() {
	dir := strings.TrimSpace(os.Getenv("YOUYU_RECOVERY_CHECK"))
	if dir == "" {
		return
	}
	stagePath := filepath.Join(dir, "recovery-stage")
	raw, err := os.ReadFile(stagePath)
	if err != nil {
		if os.IsNotExist(err) {
			close(s.unavailable)
		}
		return
	}
	if strings.TrimSpace(string(raw)) != "early" {
		return
	}
	triggerPath := filepath.Join(dir, "terminate-child")
	unavail := s.unavailable
	go func() {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-unavail:
				return
			case <-ticker.C:
				if s.closing.Load() {
					return
				}
				if _, statErr := os.Stat(triggerPath); statErr == nil {
					s.markUnavailable()
					return
				}
			}
		}
	}()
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
	if len(arguments) > 1<<16 || !json.Valid([]byte(arguments)) {
		return "", errors.New("请求参数无效")
	}
	available := true
	if s.unavailable != nil {
		select {
		case <-s.unavailable:
			available = false
		default:
		}
	}
	if method == "serviceAvailable" {
		if available {
			return "true", nil
		}
		return "false", nil
	}
	if method == "reopenService" || (method == "repair" && !available) {
		if available {
			return "", errors.New("本机服务仍在运行")
		}
		if err := s.close(); err != nil {
			return "", err
		}
		core.quitReady.Store(true)
		mygo.App.Relaunch()
		return "null", nil
	}
	if method == "prepareUpdate" || method == "cancelUpdate" || method == "resumeNetwork" || method == "prepareSleep" {
		return "", errors.New("此操作不可用")
	}
	if method == "checkForUpdates" || method == "installUpdate" {
		if arguments != "[]" {
			return "", errors.New("请求参数无效")
		}
		if err := manageUpdate(ctx, method == "installUpdate"); err != nil {
			return "", err
		}
		method = "getSnapshot"
	}
	value, err := s.call(ctx, method, json.RawMessage(arguments))
	if err != nil {
		return "", err
	}
	if shouldRefreshTrayAfterRPC(method) {
		desktop.scheduleTrayRefresh()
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
	return string(withUpdateState(value)), nil
}

func (s *Business) close() error {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.closing.Swap(true) {
		return nil
	}
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	if engine != nil {
		if err := engine.Close(); err != nil {
			s.closing.Store(false)
			return err
		}
	}
	s.markUnavailable()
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
	if verifyWindow && recoveryFixture == "1" {
		work, err := os.Getwd()
		if err != nil {
			return err
		}
		dataDir = filepath.Join(work, "recovery-profile")
	} else if verifyWindow {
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
