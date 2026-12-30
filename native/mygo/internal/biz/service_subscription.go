package biz

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (s *Service) cancelSubscriptionLocked() {
	if cancel := s.subscriptionCancel; cancel != nil {
		s.subscriptionCancel = nil
		(*cancel)()
	}
}

func (s *Service) signalScheduleReset() {
	select {
	case s.schedReset <- struct{}{}:
	default:
	}
}

func (s *Service) triggerScheduleResetLocked() {
	s.cancelSubscriptionLocked()
	s.signalScheduleReset()
}

func (s *Service) canScheduleRefresh() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.status == "running" && !s.recoveryNeeded && !s.sleeping && !s.installing && !s.closing.Load() && s.mihomo.IsRunning()
}

func (s *Service) refreshScheduled() {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	select {
	case <-s.schedReset:
		return
	default:
	}
	if s.subscriptionCancel != nil || !s.canScheduleRefresh() {
		return
	}
	ctx, cancel := s.withOperation(context.Background(), nil)
	defer cancel()
	err := s.refreshLoadedSubscriptionLocked(ctx)
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		s.recordError(err)
	}
	s.notifyDesktop()
}

func (s *Service) runSubscriptionScheduler() {
	var alarm *time.Timer
	var due <-chan time.Time
	for {
		select {
		case <-s.schedStop:
			if alarm != nil {
				alarm.Stop()
			}
			return
		case <-s.schedReset:
		case <-due:
			s.refreshScheduled()
		}
		if alarm != nil {
			alarm.Stop()
		}
		due = nil
		if s.canScheduleRefresh() {
			if st, err := s.settings.Read(); err == nil && st.SubscriptionRefreshIntervalHours > 0 {
				delay := s.mihomo.untilRefresh(st.SubscriptionRefreshIntervalHours)
				if alarm == nil {
					alarm = time.NewTimer(delay)
				} else {
					alarm.Reset(delay)
				}
				due = alarm.C
			}
		}
	}
}

func (s *Service) fetchSubscriptionLocked(parent context.Context, address string, allowLocal bool) (*subscriptionResponse, error) {
	s.cancelSubscriptionLocked()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s.subscriptionCancel = &cancel
	receipt := s.mihomo.lastAcceptedConfig(nil, false)
	if receipt != nil && receipt.cachePath != filepath.Join(s.mihomo.workDir(), subscriptionCacheName(address)) {
		receipt = nil
	}
	var response *subscriptionResponse
	var err error
	s.withoutLifecycleLock(func() {
		proxyURL := s.proxyURL()
		if proxyURL == "" {
			if reader, ok := s.platform.(systemProxyReader); ok {
				proxyURL, _ = reader.SystemProxyURL(ctx)
			}
		}
		response, err = fetchSubscriptionWithPolicy(ctx, address, receipt, proxyURL, allowLocal)
	})
	if s.subscriptionCancel == &cancel {
		s.subscriptionCancel = nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return response, err
}

func (s *Service) refreshLoadedSubscriptionLocked(ctx context.Context) error {
	if err := s.checkMutation(); err != nil {
		return err
	}
	settings, err := s.settings.Read()
	if err != nil {
		return err
	}
	var response *subscriptionResponse
	if s.isRunning() {
		loaded := s.mihomo.LoadedSubscriptionURL()
		sourceKey := settings.EffectiveSourceKey()
		if loaded == "" || sourceKey != loaded {
			return errors.New("订阅已变化，请先刷新")
		}
		if settings.ManualNodeLinks() == "" && settings.LocalYAMLID() == "" {
			response, err = s.fetchSubscriptionLocked(ctx, settings.SubscriptionURL, settings.ActiveAllowLocal())
			if err != nil {
				return err
			}
			if !s.isRunning() || s.closing.Load() {
				return context.Canceled
			}
			settings, err = s.settings.Read()
			if err != nil {
				return err
			}
			if settings.EffectiveSourceKey() != loaded {
				return context.Canceled
			}
		}
	}
	before := s.mihomo.lastAcceptedConfig(nil, false)
	if err = s.reloadSubscription(ctx, settings, refreshSubscription, nil, response); err != nil {
		return err
	}
	s.recordAcceptedSubscriptionMetadata(settings)
	after := s.mihomo.lastAcceptedConfig(nil, false)
	s.subscriptionUpdated(before == nil || after == nil || before.rendered != after.rendered)
	return nil
}

func (st AppSettings) subscriptionIndex(id string) int {
	return slices.IndexFunc(st.Subscriptions, func(p SubscriptionProfile) bool { return p.ID == id })
}

func withSubscriptions(current, edited AppSettings) AppSettings {
	next := current
	next.Subscriptions, next.ActiveSubscriptionID = edited.Subscriptions, edited.ActiveSubscriptionID
	next.LocalSubscriptionURL = "" // Derive the URL from the new active profile.
	next.SubscriptionPreferences = cloneSubscriptionPreferences(current.SubscriptionPreferences)
	switchSubscriptionPreferences(current, &next)
	return normalizeSettings(next, currentSettingsVersion)
}

func (s *Service) saveSubscriptionProfile(ctx context.Context, in SubscriptionProfileInput) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	profile := SubscriptionProfile{
		ID: strings.TrimSpace(in.ID), Name: strings.TrimSpace(in.Name), Kind: strings.TrimSpace(in.Kind),
	}
	if profile.Name == "" {
		return AppSnapshot{}, errors.New("请填写订阅名称")
	}
	var yamlBytes []byte
	switch profile.Kind {
	case "url":
		profile.URL, profile.AllowLocal = strings.TrimSpace(in.URL), in.AllowLocal
		validate := validateExternalURL
		if profile.AllowLocal {
			validate = validateLocalSubscriptionAddress
		}
		if err := validate(profile.URL); err != nil {
			return AppSnapshot{}, err
		}
	case "manual":
		var err error
		profile.NodeLinks, profile.NodeCount, err = NormalizeNodeLinks(in.NodeLinks)
		if err != nil {
			return AppSnapshot{}, err
		}
	case "yaml":
		yamlBytes = []byte(strings.TrimSpace(in.YamlContent))
		if len(yamlBytes) > maxSubscriptionBody {
			return AppSnapshot{}, errors.New("订阅文件内容过大")
		}
		if len(yamlBytes) > 0 {
			parsed := parseSubscription(yamlBytes)
			if parsed == nil {
				return AppSnapshot{}, errors.New("YAML 配置无效或缺少可用节点")
			}
			profile.ContentHash = subscriptionDigest(yamlBytes)
			profile.NodeCount = countParsedNodes(parsed)
		}
	default:
		return AppSnapshot{}, errors.New("订阅类型无效")
	}
	if profile.Kind == "manual" || len(yamlBytes) > 0 {
		profile.UpdatedAt = formatISOMillis(time.Now())
	}

	creating := profile.ID == ""
	var staged bool
	snap, err := s.mutateSubscription(ctx, func(next *AppSettings) error {
		var i int
		if creating {
			if len(next.Subscriptions) >= maxSubscriptionProfiles {
				return errors.New("订阅数量已达上限")
			}
			for profile.ID == "" || next.subscriptionIndex(profile.ID) >= 0 {
				profile.ID = "sub-" + randomHex(6)
			}
			i = len(next.Subscriptions)
			next.Subscriptions = append(next.Subscriptions, SubscriptionProfile{})
		} else {
			i = next.subscriptionIndex(profile.ID)
			if i < 0 {
				return errors.New("订阅不存在")
			}
		}
		p := &next.Subscriptions[i]
		switch {
		case profile.Kind == "yaml" && len(yamlBytes) == 0:
			if p.Kind != "yaml" || p.ContentHash == "" {
				return errors.New("请选择有效的本地 YAML 配置文件")
			}
			p.Name = profile.Name
		case profile.Kind == "url" && p.Kind == "url":
			p.replaceURL(profile.URL)
			p.Name, p.AllowLocal = profile.Name, profile.AllowLocal
		default:
			*p = profile
		}
		if in.Activate || next.ActiveSubscriptionID == "" {
			next.ActiveSubscriptionID = p.ID
		}
		if len(yamlBytes) > 0 {
			var err error
			staged, err = stageSubscriptionYAML(s.opts.DataDir, *p, yamlBytes)
			return err
		}
		return nil
	}, profileSave, nil)
	if err != nil && staged {
		s.discardStagedYAML(profile)
	}
	return snap, err
}

func (s *Service) selectSubscriptionProfile(ctx context.Context, id string) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	id = strings.TrimSpace(id)
	return s.mutateSubscription(ctx, func(st *AppSettings) error {
		if st.subscriptionIndex(id) < 0 {
			return errors.New("订阅不存在")
		}
		st.ActiveSubscriptionID = id
		return nil
	}, profileSelect, nil)
}

func (s *Service) deleteSubscriptionProfile(ctx context.Context, id string) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	id = strings.TrimSpace(id)
	return s.mutateSubscription(ctx, func(st *AppSettings) error {
		i := st.subscriptionIndex(id)
		if i < 0 {
			return errors.New("订阅不存在")
		}
		st.Subscriptions = slices.Delete(st.Subscriptions, i, i+1)
		if id == st.ActiveSubscriptionID {
			st.ActiveSubscriptionID = ""
			if len(st.Subscriptions) > 0 {
				st.ActiveSubscriptionID = st.Subscriptions[0].ID
			}
		}
		return nil
	}, profileDelete, nil)
}

type profileMutation uint8

const (
	profileSave profileMutation = iota
	profileSelect
	profileDelete
	profileRestore
)

// All profile mutations share admission, stale-fetch protection, rollback and
// cleanup. During a download only lifecycleMu is released. Rebuild the plan
// from current settings so in-flight local preference writes survive.
func (s *Service) mutateSubscription(ctx context.Context, edit func(*AppSettings) error, operation profileMutation, response *subscriptionResponse) (AppSnapshot, error) {
	s.cancelAutomatic()
	if err := s.checkMutation(); err != nil {
		return AppSnapshot{}, err
	}
	var prev, next AppSettings
	plan := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		before, err := s.settings.Read()
		if err != nil {
			return err
		}
		prev, next = before, before
		next.Subscriptions = slices.Clone(before.Subscriptions)
		if err = edit(&next); err != nil {
			return err
		}
		next = withSubscriptions(prev, next)
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}
	live := s.isRunning()
	changed := operation == profileRestore || subscriptionChanged(prev, next)
	var err error
	source := currentSubscription
	active := next.ActiveSubscription()
	if operation == profileRestore {
		source = restoreSubscription
	} else if live && changed && active != nil && active.Kind == "url" && active.ContentHash == "" {
		source = refreshSubscription
		if operation == profileDelete {
			cache := filepath.Join(s.mihomo.workDir(), subscriptionCacheName(active.URL))
			if body, e := regularFile(cache, maxSubscriptionBody); e == nil {
				source, response = cachedSubscription, &subscriptionResponse{body: body}
			}
		}
		if response == nil {
			first, target := prev, next
			response, err = s.fetchSubscriptionLocked(ctx, active.URL, active.AllowLocal)
			if err != nil && (operation != profileDelete || errors.Is(err, context.Canceled)) {
				return AppSnapshot{}, err
			}
			if !s.isRunning() || s.closing.Load() {
				return AppSnapshot{}, context.Canceled
			}
			if e := plan(); e != nil {
				return AppSnapshot{}, e
			}
			if subscriptionChanged(first, prev) || subscriptionChanged(target, next) {
				return AppSnapshot{}, context.Canceled
			}
			s.cancelAutomatic()
		}
	}
	if changed {
		s.cancelSubscriptionLocked()
	}
	var commitErr error
	commit := func() error {
		if e := ctx.Err(); e != nil {
			return e
		}
		_, next, commitErr = s.commitLocalSettings(func(current AppSettings) (AppSettings, error) {
			return withSubscriptions(current, next), nil
		}, nil)
		return commitErr
	}
	var fallbackErr error
	switch {
	case live && changed && !next.HasActiveSource():
		if err = s.stopLocked(ctx); err != nil {
			return AppSnapshot{}, err
		}
		if err = commit(); err != nil {
			if ctx.Err() == nil && s.checkMutation() == nil {
				err = errors.Join(err, s.startFromLocked(ctx, currentSubscription))
			}
			return AppSnapshot{}, err
		}
	case live && changed || operation == profileRestore:
		if err == nil {
			err = s.reloadSubscription(ctx, next, source, commit, response)
		}
		if err != nil {
			if operation != profileDelete || commitErr != nil || ctx.Err() != nil || errors.Is(err, context.Canceled) || s.checkMutation() != nil {
				return AppSnapshot{}, err
			}
			if e := s.stopLocked(context.Background()); e != nil {
				return AppSnapshot{}, errors.Join(err, e)
			}
			if e := commit(); e != nil {
				return AppSnapshot{}, errors.Join(err, e)
			}
			fallbackErr = fmt.Errorf("已删除订阅，切换至下一订阅失败，代理已停止：%w", err)
		} else {
			s.recordAcceptedSubscriptionMetadata(next)
		}
	default:
		if err = commit(); err != nil {
			return AppSnapshot{}, err
		}
	}
	s.finishProfileEdit(prev, next, changed)
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	if fallbackErr != nil {
		return AppSnapshot{}, fallbackErr
	}
	return s.ReadSnapshot(ctx)
}
