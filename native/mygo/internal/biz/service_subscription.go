package biz

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
	s.lifecycleMu.Unlock()
	proxyURL := s.proxyURL()
	if proxyURL == "" {
		if reader, ok := s.platform.(systemProxyReader); ok {
			proxyURL, _ = reader.SystemProxyURL(ctx)
		}
	}
	response, err := fetchSubscriptionWithPolicy(ctx, address, receipt, proxyURL, allowLocal)
	s.lifecycleMu.Lock()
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
	if after := s.mihomo.lastAcceptedConfig(nil, false); before != nil && after != nil && before.rendered != after.rendered && s.isRunning() {
		s.clearNetworkOverview()
	}
	s.bumpSubscriptionRevision()
	return nil
}

func (s *Service) commitSubscriptionSettings(target AppSettings) (AppSettings, error) {
	subs := cloneSubscriptionProfiles(target.Subscriptions)
	activeID := target.ActiveSubscriptionID
	localURL := target.LocalSubscriptionURL
	_, updated, err := s.commitLocalSettings(func(cur AppSettings) (AppSettings, error) {
		merged := cloneSettings(cur)
		merged.Subscriptions = cloneSubscriptionProfiles(subs)
		merged.ActiveSubscriptionID = activeID
		merged.LocalSubscriptionURL = localURL
		switchSubscriptionPreferences(cur, &merged)
		return normalizeSettings(merged, currentSettingsVersion), nil
	}, nil)
	return updated, err
}

func (s *Service) saveSubscriptionProfile(ctx context.Context, in SubscriptionProfileInput) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return AppSnapshot{}, errors.New("请填写订阅名称")
	}
	kind := strings.TrimSpace(in.Kind)
	var cleanURL, cleanLinks, yamlHash string
	var yamlBytes []byte
	var nodeCount int
	switch kind {
	case "url":
		cleanURL = strings.TrimSpace(in.URL)
		if cleanURL == "" {
			if in.AllowLocal {
				return AppSnapshot{}, errors.New("请填写有效的 HTTP 或 HTTPS 订阅地址")
			}
			return AppSnapshot{}, errors.New("请填写有效的 HTTPS 订阅地址")
		}
		if in.AllowLocal {
			if err := validateLocalSubscriptionAddress(cleanURL); err != nil {
				return AppSnapshot{}, err
			}
		} else if err := validateSubscription(&cleanURL); err != nil {
			return AppSnapshot{}, err
		}
	case "manual":
		var err error
		cleanLinks, nodeCount, err = NormalizeNodeLinks(in.NodeLinks)
		if err != nil {
			return AppSnapshot{}, err
		}
	case "yaml":
		rawYAML := strings.TrimSpace(in.YamlContent)
		if rawYAML != "" {
			if len(rawYAML) > maxSubscriptionBody {
				return AppSnapshot{}, errors.New("订阅文件内容过大")
			}
			parsed := parseSubscription([]byte(rawYAML))
			if parsed == nil {
				return AppSnapshot{}, errors.New("YAML 配置无效或缺少可用节点")
			}
			yamlBytes = []byte(rawYAML)
			yamlHash = subscriptionDigest(yamlBytes)
			nodeCount = countParsedNodes(parsed)
		} else if strings.TrimSpace(in.ID) == "" {
			return AppSnapshot{}, errors.New("请选择有效的本地 YAML 配置文件")
		}
	default:
		return AppSnapshot{}, errors.New("订阅类型无效")
	}

	origID := strings.TrimSpace(in.ID)
	newID := ""
	if origID == "" {
		newID = "sub-" + randomHex(6)
	}
	plan := func(next *AppSettings) error {
		profileID := origID
		targetIdx := -1
		if origID != "" {
			for i := range next.Subscriptions {
				if next.Subscriptions[i].ID == origID {
					targetIdx = i
					break
				}
			}
			if targetIdx < 0 {
				return errors.New("订阅不存在")
			}
		} else {
			if len(next.Subscriptions) >= maxSubscriptionProfiles {
				return errors.New("订阅数量已达上限")
			}
			for {
				collision := false
				for i := range next.Subscriptions {
					if next.Subscriptions[i].ID == newID {
						collision = true
						break
					}
				}
				if !collision {
					break
				}
				newID = "sub-" + randomHex(6)
			}
			profileID = newID
		}
		profile := SubscriptionProfile{
			ID:          profileID,
			Name:        name,
			Kind:        kind,
			URL:         cleanURL,
			AllowLocal:  kind == "url" && in.AllowLocal,
			NodeLinks:   cleanLinks,
			ContentHash: yamlHash,
		}
		if targetIdx >= 0 {
			existing := next.Subscriptions[targetIdx]
			if kind == "url" && existing.Kind == "url" && existing.URL == cleanURL {
				profile.Userinfo = cloneUserinfo(existing.Userinfo)
				profile.ContentHash = existing.ContentHash
				profile.UpdatedAt = existing.UpdatedAt
				profile.NodeCount = existing.NodeCount
			}
			if kind == "manual" {
				profile.NodeCount = nodeCount
				profile.UpdatedAt = formatISOMillis(time.Now())
			}
			if kind == "yaml" {
				if len(yamlBytes) > 0 {
					profile.NodeCount = nodeCount
					profile.UpdatedAt = formatISOMillis(time.Now())
				} else {
					if existing.Kind != "yaml" || existing.ContentHash == "" {
						return errors.New("请选择有效的本地 YAML 配置文件")
					}
					profile.ContentHash = existing.ContentHash
					profile.NodeCount = existing.NodeCount
					profile.UpdatedAt = existing.UpdatedAt
				}
			}
			next.Subscriptions[targetIdx] = profile
		} else {
			if kind == "manual" || kind == "yaml" {
				profile.NodeCount = nodeCount
				profile.UpdatedAt = formatISOMillis(time.Now())
			}
			next.Subscriptions = append(next.Subscriptions, profile)
		}
		if in.Activate || next.ActiveSubscriptionID == "" {
			next.ActiveSubscriptionID = profile.ID
		}

		if len(yamlBytes) > 0 {
			return saveSubscriptionYAML(s.opts.DataDir, profile, yamlBytes)
		}
		return nil
	}
	return s.mutateSubscription(ctx, plan, profileSave, nil)
}

func (s *Service) selectSubscriptionProfile(ctx context.Context, id string) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	return s.mutateSubscription(ctx, func(st *AppSettings) error {
		st.ActiveSubscriptionID = strings.TrimSpace(id)
		if st.ActiveSubscription() == nil {
			return errors.New("订阅不存在")
		}
		return nil
	}, profileSelect, nil)
}

func (s *Service) deleteSubscriptionProfile(ctx context.Context, id string) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	id = strings.TrimSpace(id)
	return s.mutateSubscription(ctx, func(st *AppSettings) error {
		for i, p := range st.Subscriptions {
			if p.ID != id {
				continue
			}
			st.Subscriptions = append(st.Subscriptions[:i], st.Subscriptions[i+1:]...)
			if id == st.ActiveSubscriptionID {
				st.ActiveSubscriptionID = ""
				if len(st.Subscriptions) > 0 {
					st.ActiveSubscriptionID = st.Subscriptions[0].ID
				}
			}
			return nil
		}
		return errors.New("订阅不存在")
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
		prev, next = before, cloneSettings(before)
		if err = edit(&next); err != nil {
			return err
		}
		next.LocalSubscriptionURL = ""
		if p := next.ActiveSubscription(); p != nil && p.Kind == "url" {
			next.LocalSubscriptionURL = p.URL
		}
		switchSubscriptionPreferences(prev, &next)
		next = normalizeSettings(next, currentSettingsVersion)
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
	} else if live && changed && active != nil && active.Kind == "url" {
		source = refreshSubscription
		needFetch := true
		if active.ContentHash != "" {
			source = currentSubscription
			needFetch = false
		} else if operation == profileDelete {
			source = preferSavedSubscription
			_, cacheErr := regularFile(filepath.Join(s.mihomo.workDir(), subscriptionCacheName(next.EffectiveSourceKey())), maxSubscriptionBody)
			needFetch = cacheErr != nil
		}
		if needFetch {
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
		var updated AppSettings
		updated, commitErr = s.commitSubscriptionSettings(next)
		if commitErr == nil {
			next = updated
		}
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
	if operation != profileSelect {
		s.reconcileSubscriptionFiles(prev, next)
		s.reconcileUserinfoCacheLocked(next)
	}
	if changed {
		s.clearNetworkOverview()
		s.bumpSubscriptionRevision()
	}
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	if fallbackErr != nil {
		return AppSnapshot{}, fallbackErr
	}
	return s.ReadSnapshot(ctx)
}
