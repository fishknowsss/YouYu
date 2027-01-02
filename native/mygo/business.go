package main

import (
	"context"
	"encoding/json"
	"errors"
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
var NodeTestsUpdated = mygo.NewEvent[biz.NodeTestProgress]("youyu:node-tests")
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
	var platform biz.PlatformAdapter
	finishFixture := func() {}
	if verifyWindow {
		finish, err := verification.fixture()
		if err != nil {
			return err
		}
		if !liveNetworkCheck {
			platform = verification.platform(resourceDir)
		}
		finishFixture = finish
	}
	engine, err := biz.NewService(biz.Options{
		ApplicationIcon: newUsageIcons(),
		Platform:        platform,
		ProbeExit:       !liveNetworkCheck,
		ResourcesDir:    resourceDir,
		MihomoSHA256:    mihomoDigest,
		DataDir:         dataDir,
		AppVersion:      productVersion,
		Update:          updateState,
		OnSnapshot:      desktop.rememberTraySnapshot,
		OnUpdateReady:   updateChecks.networkReady,
		OnNodeTests: func(ctx context.Context, progress biz.NodeTestProgress) {
			if h, ok := ctx.Value(nativeCaller{}).(*home); ok {
				h.post(func() { h.nodeProgress(progress) })
				return
			}
			w := mygo.CallerWindow(ctx)
			if w != nil && desktop.isMainWindow(w) && mygo.CallerPage(ctx) == w.Page() && ctx.Err() == nil {
				_ = NodeTestsUpdated.Emit(w, progress)
			}
		},
		OnConnectivity: func(ctx context.Context, progress biz.ConnectivityProgress) {
			if h, ok := ctx.Value(nativeCaller{}).(*home); ok {
				h.post(func() { h.connectivityProgress(progress) })
				return
			}
			w := mygo.CallerWindow(ctx)
			if w != nil && desktop.isMainWindow(w) && mygo.CallerPage(ctx) == w.Page() && ctx.Err() == nil {
				_ = ConnectivityUpdated.Emit(w, progress)
			}
		},
		GetOpenAtLogin: desktop.loginEnabled.Load,
		SetOpenAtLogin: desktop.setLoginItem,
		OnSettingsChanged: func(st biz.AppSettings) {
			updatePolicyChanged(st.UpdateProxyOnly)
			desktop.action(func() { desktop.applySettingsChangedLocked(st) })
			desktop.scheduleTrayRefresh()
		},
		TunnelCall:           nativeTunnel,
		DeferSettingsUpgrade: acceptingInstallation,
	})
	if err != nil {
		finishFixture()
		return err
	}
	s.engine = engine
	s.finishFixture = finishFixture
	return nil
}

// Native actions already have Go values. Only encode the individual
// arguments needed by the shared business operation.
func (s *Business) call(ctx context.Context, method string, inputs ...any) (any, error) {
	args := make([]json.RawMessage, len(inputs))
	for i, input := range inputs {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		args[i] = data
	}
	return s.execute(ctx, method, args)
}

func (s *Business) execute(ctx context.Context, method string, args []json.RawMessage) (any, error) {
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	if engine == nil {
		return nil, errors.New("业务服务已关闭")
	}
	return engine.Execute(ctx, method, args)
}

func (s *Business) currentSettings() (biz.AppSettings, bool) {
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	if engine == nil {
		return biz.AppSettings{}, false
	}
	st, err := engine.CurrentSettings()
	if err != nil {
		return biz.AppSettings{}, false
	}
	return st, true
}

type diagnosticResult struct {
	Canceled      bool `json:"canceled"`
	ExportedCount int  `json:"exportedCount"`
}

func (s *Business) Invoke(ctx context.Context, method string, arguments json.RawMessage, nodesRevision uint64) (any, error) {
	w := mygo.CallerWindow(ctx)
	if w == nil || w.Page() == nil || !desktop.isMainWindow(w) || mygo.CallerPage(ctx) != w.Page() {
		return nil, errors.New("没有业务操作权限")
	}
	return s.invokeWindow(ctx, w, method, arguments, nodesRevision)
}
func (s *Business) invokeWindow(ctx context.Context, w *mygo.Window, method string, arguments json.RawMessage, nodesRevision uint64) (any, error) {
	args, err := biz.ParseWindowRequest(method, arguments)
	if err != nil {
		return nil, err
	}
	if method == "previewBackup" || method == "exportBackup" {
		s.mu.Lock()
		engine := s.engine
		s.mu.Unlock()
		if engine == nil {
			return nil, errors.New("业务服务已关闭")
		}
		var password string
		if json.Unmarshal(args[0], &password) != nil {
			return nil, errors.New("密码无效")
		}
		if method == "exportBackup" {
			path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w, Title: "加密备份", DefaultPath: "YouYu.youyu"})
			if err != nil || path == "" {
				return false, err
			}
			err = engine.ExportBackup(ctx, password, path)
			return err == nil, err
		}
		path := ""
		if len(args) != 2 || string(args[1]) != "true" {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: "选择配置备份"})
			if err != nil || len(paths) != 1 {
				return biz.BackupPreview{Canceled: true}, err
			}
			path = paths[0]
		}
		return engine.PreviewBackup(ctx, password, path)
	}
	if method == "checkForUpdates" || method == "installUpdate" {
		if err := manageUpdate(ctx, method == "installUpdate"); err != nil {
			return nil, err
		}
		method = "getSnapshot"
	}
	// Tests belong to the active connection, even when the window hibernates.
	// Explicit cancellation and service shutdown still own the operations.
	switch method {
	case "testNode", "testAllNodes", "testNodeBandwidth", "testConnectivity", "testAllConnectivity":
		ctx = context.WithoutCancel(ctx)
	}
	value, err := s.execute(ctx, method, args)
	if err != nil {
		return nil, err
	}
	// A revision belongs to this app process. The caller captures its own
	// list for this request so concurrent operations can finish out of order.
	if snap, ok := value.(biz.AppSnapshot); ok && nodesRevision != 0 && snap.NodesRevision == nodesRevision {
		snap.Nodes = nil
		return snap, nil
	}
	if method == "exportDiagnostics" {
		report, ok := value.(biz.DiagnosticExportPayload)
		if !ok {
			return nil, errors.New("无法生成诊断日志")
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w, Title: "导出诊断日志", DefaultPath: "YouYu-诊断日志.txt"})
		if err != nil {
			return nil, err
		}
		if path == "" {
			return diagnosticResult{Canceled: true}, nil
		}
		if err = os.WriteFile(path, []byte("\uFEFF"+report.Text), 0600); err != nil {
			return nil, err
		}
		return diagnosticResult{ExportedCount: report.Count}, nil
	}
	return value, nil
}

func (s *Business) close(repair bool) error {
	if repair {
		return s.closeEngine((*biz.Service).CloseForRepair)
	}
	return s.closeEngine((*biz.Service).Close)
}

func (s *Business) closeEngine(closeService func(*biz.Service) error) error {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.closing.Swap(true) {
		return nil
	}
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	if engine != nil {
		if err := closeService(engine); err != nil {
			s.closing.Store(false)
			return err
		}
	}
	closeTunnel()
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
	if runtime.GOOS != "windows" {
		mygo.SetFrontend(os.DirFS(filepath.Join(resourceDir, "web")))
	}
	return service.start()
}
