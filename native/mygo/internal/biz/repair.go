package biz

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

func (s *Service) repairProgress() RepairProgress {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	r := s.repairState
	r.Checks = append([]string{}, r.Checks...)
	return r
}

func (s *Service) repairStep(stage, check string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.repairState.Stage = stage
	if check != "" {
		s.repairState.Checks = append(s.repairState.Checks, check)
		s.logs.journal.record(RuntimeEvent{ID: s.repairTrace, Category: "网络", Stage: "修复", Message: check})
	}
}

func (s *Service) repair(ctx context.Context, request *OperationRequest) (snap AppSnapshot, err error) {
	if !s.repairActive.CompareAndSwap(false, true) {
		return snap, errors.New("正在修复，请稍候")
	}
	defer s.repairActive.Store(false)
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if err = ctx.Err(); err != nil {
		return
	}
	s.stateMu.Lock()
	recovering, running, tunnel := s.recoveryNeeded, s.status == "running", s.tunnelActive
	busy := s.installing || s.sleeping
	previous, count := s.lastError, s.errorCount
	s.repairTrace, _ = ctx.Value(eventContextKey{}).(string)
	if s.repairTrace == "" {
		s.repairTrace = randomHex(8)
	}
	s.repairState = RepairProgress{Stage: "检查代理状态"}
	if request != nil {
		s.repairState.RequestID = request.RequestID
	}
	s.stateMu.Unlock()
	if busy || s.closing.Load() {
		s.repairStep("", "")
		return snap, errors.New("稍后再试")
	}
	issue := ClassifyDiagnosticIssue(previous)
	rulesIssue := containsAny(strings.ToLower(previous), "规则集", "rule provider", "ruleset")
	resolved := false
	summary := "检查完成"
	defer func() {
		s.stateMu.Lock()
		s.repairState.Stage = ""
		if err == nil {
			s.repairState.Summary = summary
		} else if errors.Is(err, context.Canceled) {
			s.repairState.Summary = "已取消"
		} else {
			s.repairState.Summary = RedactDiagnosticText(err.Error())
		}
		s.stateMu.Unlock()
		if err == nil {
			r := s.repairProgress()
			snap.Diagnostics.Repair = &r
		}
	}()
	if recovering || running && !s.mihomo.IsRunning() {
		if err = s.stopLocked(ctx); err != nil {
			return
		}
		summary = "已完成断开"
		resolved = issue == "system-proxy" || issue == "kernel"
		s.repairStep("", "系统网络已恢复，保持未连接")
	} else {
		st, e := s.settings.Read()
		if e != nil {
			return snap, e
		}
		if !running {
			if err = s.restoreNetwork(ctx); err != nil {
				return
			}
			s.repairStep("检查本机配置", "已检查系统代理残留")
			resolved = issue == "system-proxy"
		}
		if !st.HasActiveSource() {
			return snap, errors.New("请先添加订阅")
		}
		if err = s.mihomo.verifyBinary(); err != nil {
			return
		}
		s.repairStep("检查订阅和规则", "内核文件校验通过")
		if issue == "subscription" && !rulesIssue || !running && !s.hasLocalSource(st) {
			if err = s.refreshLoadedSubscriptionLocked(ctx); err != nil {
				if ctx.Err() != nil {
					return snap, ctx.Err()
				}
				// Authentication failures must never be reported as a successful refresh.
				if !running && st.ManualNodeLinks() == "" && st.LocalYAMLID() == "" && s.hasLocalSource(st) {
					if _, e = s.mihomo.prepareConfiguration(ctx, st, RuntimePorts{}, currentSubscription, nil, nil); e == nil {
						s.repairStep("", "已验证上次保存的订阅，未覆盖缓存")
					}
				}
				return
			}
			if running != s.isRunning() || s.closing.Load() {
				return snap, context.Canceled
			}
			latest, readErr := s.settings.Read()
			if readErr != nil {
				return snap, readErr
			}
			if subscriptionChanged(st, latest) {
				return snap, context.Canceled
			}
			st = latest
			s.stateMu.Lock()
			tunnel = s.tunnelActive
			s.stateMu.Unlock()
			s.repairStep("检查运行环境", "当前订阅校验通过")
			summary = "已重新验证订阅"
			resolved = resolved || issue == "subscription" && !rulesIssue
		} else if !running {
			if _, err = s.mihomo.prepareConfiguration(ctx, st, RuntimePorts{}, currentSubscription, nil, nil); err != nil {
				return
			}
			s.repairStep("检查运行环境", "本机订阅配置校验通过")
		}
		if st.RuleProfile == "ruleset" {
			s.repairStep("检查智能规则", "")
			if err = s.mihomo.repairRulesets(ctx, st.AdBlockEnabled, s.proxyURL()); err != nil {
				return
			}
			s.repairStep("检查运行环境", "内核已验证本机智能规则文件")
			if rulesIssue {
				if running {
					s.repairStep("检查运行环境", "当前会话的规则集仍需重新连接后复核")
				} else {
					resolved = true
				}
			}
		}
		if !running {
			if _, err = AllocateRuntimePorts(st.CustomMixedPort, st.AllowLan); err != nil {
				return
			}
			s.repairStep("", "监听端口可用，未启动代理")
			if st.TUNEnabled {
				if _, err = s.mihomo.readPhysicalUplink(ctx); err != nil {
					return
				}
				if s.platform.PlatformName() == "darwin" {
					if err = s.opts.TunnelCall(ctx, "probe", TunnelTarget{}); err != nil {
						return snap, errors.New("TUN 服务不可用，请手动连接并确认授权")
					}
					s.repairStep("", "TUN 服务已就绪")
				}
			}
			if previous != "" && !resolved {
				summary = "本机检查完成"
				s.repairStep("", "请连接后复测，原故障尚未确认恢复")
			}
		} else {
			if err = s.repairSession(ctx, st, tunnel); err != nil {
				return
			}
			summary = "本地端口访问测试通过"
			resolved = resolved || issue == "kernel" || issue == "dns" || issue == "system-proxy" && st.SystemProxyEnabled
			if issue == "network" {
				s.repairStep("", "仅复测了通用测试地址，请重试原来失败的网站")
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return
	}
	s.stateMu.Lock()
	if count == s.errorCount && previous == s.lastError && resolved {
		s.lastError = ""
	}
	remaining := s.lastError
	s.stateMu.Unlock()
	if remaining != "" {
		summary = "仍有问题待处理"
		s.repairStep("", remaining)
	}
	snap, err = s.ReadSnapshot(ctx)
	return
}

func (s *Service) hasLocalSource(st AppSettings) bool {
	if st.ManualNodeLinks() != "" || st.LocalYAMLID() != "" {
		return true
	}
	_, err := regularFile(filepath.Join(s.mihomo.workDir(), subscriptionCacheName(st.EffectiveSourceKey())), maxSubscriptionBody)
	return err == nil
}

func (s *Service) repairSession(ctx context.Context, st AppSettings, tunnel bool) error {
	s.repairStep("检查系统代理和隧道", "")
	if err := s.verifyOwnedProxy(ctx); err != nil {
		return err
	}
	if st.SystemProxyEnabled {
		s.repairStep("检查系统代理和隧道", "系统代理归属检查通过")
	}
	if tunnel {
		changed, err := s.reconcileTunnelUplinkLocked(ctx)
		if err != nil {
			return err
		}
		if changed {
			s.repairStep("检查系统代理和隧道", "已更新隧道出口网卡")
		}
		if err := s.opts.TunnelCall(ctx, "status", s.mihomo.tunnelTarget()); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err = s.changeTunnel(ctx, false); err != nil {
				return err
			}
			if err = s.resumeTunnel(ctx); err != nil {
				return errors.Join(errors.New("系统隧道异常，请重新连接"), s.stopLocked(context.Background()))
			}
		}
		s.repairStep("检查域名解析", "TUN 服务响应正常")
	}
	s.repairStep("检查内核和域名解析", "")
	probe := func() (flushed, alive bool) {
		t := s.mihomo.tunnelTarget()
		if !ownsRuntimePortsWithLAN(t.ProcessID, s.mihomo.Ports(), st.AllowLan) {
			return false, false
		}
		flushed, err := s.mihomo.flushDNSAndCheck(ctx, true)
		return flushed, err == nil
	}
	flushed, alive := probe()
	if !alive {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.verifyOwnedProxy(ctx); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.stopLocked(ctx); err != nil {
			return err
		}
		if tunnel {
			return errors.New("系统隧道已停止，请重新连接")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		r := s.restartDecision(ctx, s.opts.AppVersion, true, true)
		if err := s.resumeLocked(ctx, &r); err != nil {
			return err
		}
		if flushed, alive = probe(); !alive {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("内核重新启动后仍无法响应")
		}
		s.repairStep("检查内核和域名解析", "已从本机配置恢复内核")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !flushed {
		return errors.New("DNS 缓存刷新失败，请断开后重新连接")
	}
	s.repairStep("复测当前线路", "本机端口正常，已刷新 DNS 缓存")
	if err := s.verifyOwnedProxy(ctx); err != nil {
		return err
	}
	if err := s.testRepairRoute(ctx); err != nil {
		return err
	}
	s.repairStep("", "已通过本地端口访问通用测试地址")
	return nil
}

func (s *Service) testRepairRoute(ctx context.Context) error {
	urls, timeout := s.mihomo.delayTestConfig()
	proxy := s.proxyURL()
	if proxy == "" {
		return errors.New("代理内核已停止")
	}
	c, err := newProxiedHTTPClient(proxy, time.Duration(timeout)*time.Millisecond)
	if err != nil {
		return err
	}
	defer c.CloseIdleConnections()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, target := range urls {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if e != nil {
			continue
		}
		resp, e := c.Do(req)
		if e == nil {
			resp.Body.Close()
			if resp.StatusCode == healthCheckExpectedStatus {
				return nil
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return errors.New("网络异常，当前线路复测失败，请检查网络或切换节点")
}

func (s *Service) verifyOwnedProxy(ctx context.Context) error {
	if !s.systemProxyEnabled() {
		return nil
	}
	if platform, ok := s.platform.(interface {
		verifyOwnedProxy(context.Context, string, int) error
	}); ok {
		return platform.verifyOwnedProxy(ctx, s.proxyRec, s.mihomo.Ports().MixedPort)
	}
	return nil
}

// Called only by the native tray. A normal quit never creates a resume file.
func (s *Service) CloseForRepair() error { return s.closeService(repairExit) }

func (s *Service) canResume(ctx context.Context) bool {
	s.stateMu.Lock()
	blocked := s.recoveryNeeded || s.installing || s.tunnelActive || s.sleeping
	s.stateMu.Unlock()
	return !blocked && s.isRunning() && s.verifyOwnedProxy(ctx) == nil
}
