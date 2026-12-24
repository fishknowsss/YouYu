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

func (s *Service) triggerScheduleReset() {
	s.cancelSubscriptionLocked()
	select {
	case s.schedReset <- struct{}{}:
	default:
	}
}

func (s *Service) canScheduleRefresh() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.status == "running" && !s.sleeping && !s.installing && !s.closing.Load() && s.mihomo.IsRunning()
}

func (s *Service) refreshScheduled() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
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

func (s *Service) fetchSubscriptionLocked(parent context.Context, address string) (*subscriptionResponse, error) {
	s.cancelSubscriptionLocked()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s.subscriptionCancel = &cancel
	receipt := s.mihomo.lastAcceptedConfig(nil, false)
	if receipt != nil && receipt.cachePath != filepath.Join(s.mihomo.workDir(), subscriptionCacheName(address)) {
		receipt = nil
	}
	s.opMu.Unlock()
	proxyURL := s.proxyURL()
	if proxyURL == "" {
		if reader, ok := s.platform.(systemProxyReader); ok {
			proxyURL, _ = reader.SystemProxyURL(ctx)
		}
	}
	response, err := fetchSubscription(ctx, address, receipt, proxyURL)
	s.opMu.Lock()
	if s.subscriptionCancel == &cancel {
		s.subscriptionCancel = nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return response, err
}

func (s *Service) refreshLoadedSubscriptionLocked(ctx context.Context) error {
	settings, err := s.settings.Read()
	if err != nil {
		return err
	}
	c := s.cloud.Load()
	ctx, cancel := c.bind(ctx)
	defer cancel()
	snap := c.active()
	settings = withCloudConfig(settings, snap)
	var response *subscriptionResponse
	if s.isRunning() {
		loaded := s.mihomo.LoadedSubscriptionURL()
		sourceKey := settings.EffectiveSourceKey()
		if loaded == "" || sourceKey != loaded {
			return errors.New("订阅已变化，请先刷新")
		}
		if settings.ManualNodeLinks() == "" {
			response, err = s.fetchSubscriptionLocked(ctx, settings.SubscriptionURL)
			if err != nil {
				return err
			}
			if !s.isRunning() || s.cloud.Load() != c || s.closing.Load() {
				return context.Canceled
			}
			settings, err = s.settings.Read()
			if err != nil {
				return err
			}
			snap = c.active()
			settings = withCloudConfig(settings, snap)
			if settings.EffectiveSourceKey() != loaded {
				return context.Canceled
			}
		}
	}
	if err = s.mihomo.reloadWithResponse(ctx, settings, snap.Config, refreshSubscription, nil, response); err != nil {
		return err
	}
	s.recordAcceptedSubscriptionMetadata(settings)
	s.bumpSubscriptionRevision()
	return nil
}

func (s *Service) saveSubscriptionProfile(ctx context.Context, in SubscriptionProfileInput) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.cancelAutomaticLocked()

	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return AppSnapshot{}, errors.New("请填写订阅名称")
	}
	kind := strings.TrimSpace(in.Kind)
	var cleanURL, cleanLinks string
	var manualCount int
	switch kind {
	case "url":
		cleanURL = strings.TrimSpace(in.URL)
		if cleanURL == "" {
			return AppSnapshot{}, errors.New("请填写有效的 HTTPS 订阅地址")
		}
		if err := validateSubscription(&cleanURL); err != nil {
			return AppSnapshot{}, err
		}
	case "manual":
		var err error
		cleanLinks, manualCount, err = NormalizeNodeLinks(in.NodeLinks)
		if err != nil {
			return AppSnapshot{}, err
		}
	default:
		return AppSnapshot{}, errors.New("订阅类型无效")
	}

	c := s.cloud.Load()
	var snap ActiveRemoteConfigSnapshot
	var prev, next, updated AppSettings
	origID := strings.TrimSpace(in.ID)
	newID := ""
	if origID == "" {
		newID = "sub-" + randomHex(6)
	}
	plan := func() error {
		before, err := s.settings.Read()
		if err != nil {
			return err
		}
		snap = c.active()
		next = cloneSettings(before)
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
			ID:        profileID,
			Name:      name,
			Kind:      kind,
			URL:       cleanURL,
			NodeLinks: cleanLinks,
		}
		if targetIdx >= 0 {
			existing := next.Subscriptions[targetIdx]
			if kind == "url" && existing.Kind == "url" && existing.URL == cleanURL {
				profile.Userinfo = cloneUserinfo(existing.Userinfo)
				profile.UpdatedAt = existing.UpdatedAt
				profile.NodeCount = existing.NodeCount
			}
			if kind == "manual" {
				profile.NodeCount = manualCount
				profile.UpdatedAt = formatISOMillis(time.Now())
			}
			next.Subscriptions[targetIdx] = profile
		} else {
			if kind == "manual" {
				profile.NodeCount = manualCount
				profile.UpdatedAt = formatISOMillis(time.Now())
			}
			next.Subscriptions = append(next.Subscriptions, profile)
		}
		if in.Activate || next.ActiveSubscriptionID == "" {
			next.ActiveSubscriptionID = profile.ID
		}
		if next.ActiveSubscriptionID == profile.ID {
			if profile.Kind == "url" {
				next.LocalSubscriptionURL = profile.URL
			} else {
				next.LocalSubscriptionURL = ""
			}
		}
		next = normalizeSettings(next, currentSettingsVersion)
		prev, updated = withCloudConfig(before, snap), withCloudConfig(next, snap)
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}

	wasRunning := s.isRunning()
	subChanged := prev.EffectiveSourceFingerprint() != updated.EffectiveSourceFingerprint()
	var response *subscriptionResponse
	var err error
	if wasRunning && subChanged && updated.ManualNodeLinks() == "" && updated.SubscriptionURL != "" {
		firstFP, address := prev.EffectiveSourceFingerprint(), updated.SubscriptionURL
		fetchCtx, done := c.bind(ctx)
		response, err = s.fetchSubscriptionLocked(fetchCtx, address)
		done()
		if err != nil {
			return AppSnapshot{}, err
		}
		if !s.isRunning() || s.cloud.Load() != c || s.closing.Load() {
			return AppSnapshot{}, context.Canceled
		}
		if err = plan(); err != nil {
			return AppSnapshot{}, err
		}
		if prev.EffectiveSourceFingerprint() != firstFP || updated.SubscriptionURL != address {
			return AppSnapshot{}, context.Canceled
		}
		s.cancelAutomaticLocked()
	}

	commit := func() error { return s.settings.save(next) }
	if wasRunning && subChanged {
		var cancel context.CancelFunc
		ctx, cancel = c.bind(ctx)
		defer cancel()
		source := refreshSubscription
		if updated.ManualNodeLinks() != "" {
			source = currentSubscription
		}
		err = s.mihomo.reloadWithResponse(ctx, updated, snap.Config, source, commit, response)
		if err != nil {
			return AppSnapshot{}, err
		}
		s.recordAcceptedSubscriptionMetadata(updated)
		s.reconcileSubscriptionFiles(prev, updated)
		s.reconcileUserinfoCacheLocked(next, snap)
		s.clearNetworkOverview()
		s.bumpSubscriptionRevision()
	} else {
		if err = commit(); err != nil {
			return AppSnapshot{}, err
		}
		s.reconcileSubscriptionFiles(prev, updated)
		s.reconcileUserinfoCacheLocked(next, snap)
	}
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}

func (s *Service) selectSubscriptionProfile(ctx context.Context, id string) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.cancelAutomaticLocked()

	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}
	id = strings.TrimSpace(id)
	c := s.cloud.Load()
	var snap ActiveRemoteConfigSnapshot
	var prev, next, updated AppSettings
	plan := func() error {
		before, err := s.settings.Read()
		if err != nil {
			return err
		}
		snap = c.active()
		if cfg := snap.Config; cfg != nil && cfg.SubscriptionURL != "" {
			return errors.New("请在云服务中修改云端配置")
		}
		next = cloneSettings(before)
		found := -1
		for i := range next.Subscriptions {
			if next.Subscriptions[i].ID == id {
				found = i
				break
			}
		}
		if found < 0 {
			return errors.New("订阅不存在")
		}
		next.ActiveSubscriptionID = id
		if next.Subscriptions[found].Kind == "url" {
			next.LocalSubscriptionURL = next.Subscriptions[found].URL
		} else {
			next.LocalSubscriptionURL = ""
		}
		next = normalizeSettings(next, currentSettingsVersion)
		prev, updated = withCloudConfig(before, snap), withCloudConfig(next, snap)
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}

	wasRunning := s.isRunning()
	subChanged := prev.EffectiveSourceFingerprint() != updated.EffectiveSourceFingerprint()
	var response *subscriptionResponse
	var err error
	if wasRunning && subChanged && updated.ManualNodeLinks() == "" && updated.SubscriptionURL != "" {
		firstFP, address := prev.EffectiveSourceFingerprint(), updated.SubscriptionURL
		fetchCtx, done := c.bind(ctx)
		response, err = s.fetchSubscriptionLocked(fetchCtx, address)
		done()
		if err != nil {
			return AppSnapshot{}, err
		}
		if !s.isRunning() || s.cloud.Load() != c || s.closing.Load() {
			return AppSnapshot{}, context.Canceled
		}
		if err = plan(); err != nil {
			return AppSnapshot{}, err
		}
		if prev.EffectiveSourceFingerprint() != firstFP || updated.SubscriptionURL != address {
			return AppSnapshot{}, context.Canceled
		}
		s.cancelAutomaticLocked()
	}

	commit := func() error { return s.settings.save(next) }
	if wasRunning && subChanged {
		var cancel context.CancelFunc
		ctx, cancel = c.bind(ctx)
		defer cancel()
		source := refreshSubscription
		if updated.ManualNodeLinks() != "" {
			source = currentSubscription
		}
		err = s.mihomo.reloadWithResponse(ctx, updated, snap.Config, source, commit, response)
		if err != nil {
			return AppSnapshot{}, err
		}
		s.recordAcceptedSubscriptionMetadata(updated)
		s.clearNetworkOverview()
		s.bumpSubscriptionRevision()
	} else {
		if err = commit(); err != nil {
			return AppSnapshot{}, err
		}
	}
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}

func (s *Service) deleteSubscriptionProfile(ctx context.Context, id string) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.cancelAutomaticLocked()

	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}
	id = strings.TrimSpace(id)
	c := s.cloud.Load()
	var snap ActiveRemoteConfigSnapshot
	var prev, next, updated AppSettings
	plan := func() error {
		before, err := s.settings.Read()
		if err != nil {
			return err
		}
		snap = c.active()
		next = cloneSettings(before)
		idx := -1
		for i := range next.Subscriptions {
			if next.Subscriptions[i].ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			return errors.New("订阅不存在")
		}
		next.Subscriptions = append(next.Subscriptions[:idx], next.Subscriptions[idx+1:]...)
		if next.ActiveSubscriptionID == id {
			if len(next.Subscriptions) > 0 {
				next.ActiveSubscriptionID = next.Subscriptions[0].ID
				if next.Subscriptions[0].Kind == "url" {
					next.LocalSubscriptionURL = next.Subscriptions[0].URL
				} else {
					next.LocalSubscriptionURL = ""
				}
			} else {
				next.ActiveSubscriptionID = ""
				next.LocalSubscriptionURL = ""
			}
		}
		next = normalizeSettings(next, currentSettingsVersion)
		prev, updated = withCloudConfig(before, snap), withCloudConfig(next, snap)
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}

	wasRunning := s.isRunning()
	subChanged := prev.EffectiveSourceFingerprint() != updated.EffectiveSourceFingerprint()
	var response *subscriptionResponse
	var fetchErr error
	if wasRunning && subChanged && updated.HasActiveSource() && updated.ManualNodeLinks() == "" && updated.SubscriptionURL != "" {
		cache := filepath.Join(s.mihomo.workDir(), subscriptionCacheName(updated.EffectiveSourceKey()))
		if _, cacheErr := regularFile(cache, maxSubscriptionBody); cacheErr != nil {
			firstFP, address := prev.EffectiveSourceFingerprint(), updated.SubscriptionURL
			fetchCtx, done := c.bind(ctx)
			response, fetchErr = s.fetchSubscriptionLocked(fetchCtx, address)
			done()
			if err := ctx.Err(); err != nil {
				return AppSnapshot{}, err
			}
			if errors.Is(fetchErr, context.Canceled) {
				return AppSnapshot{}, context.Canceled
			}
			if !s.isRunning() || s.cloud.Load() != c || s.closing.Load() {
				return AppSnapshot{}, context.Canceled
			}
			if err := plan(); err != nil {
				return AppSnapshot{}, err
			}
			if prev.EffectiveSourceFingerprint() != firstFP || updated.SubscriptionURL != address {
				return AppSnapshot{}, context.Canceled
			}
			s.cancelAutomaticLocked()
			subChanged = prev.EffectiveSourceFingerprint() != updated.EffectiveSourceFingerprint()
		}
	}

	commit := func() error { return s.settings.save(next) }
	switch {
	case wasRunning && subChanged && !updated.HasActiveSource():
		err := s.stopLocked(ctx)
		if err == nil {
			err = commit()
		}
		if err != nil && !s.isRunning() && ctx.Err() == nil && !s.closing.Load() {
			err = errors.Join(err, s.startLocked(ctx))
		}
		if err != nil {
			return AppSnapshot{}, err
		}
		s.reconcileSubscriptionFiles(prev, updated)
		s.reconcileUserinfoCacheLocked(next, snap)
		s.bumpSubscriptionRevision()
	case wasRunning && subChanged:
		var err error
		if fetchErr != nil {
			err = fetchErr
		} else {
			var cancel context.CancelFunc
			ctx, cancel = c.bind(ctx)
			defer cancel()
			source := preferSavedSubscription
			if updated.ManualNodeLinks() != "" {
				source = currentSubscription
			}
			err = s.mihomo.reloadWithResponse(ctx, updated, snap.Config, source, commit, response)
		}
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return AppSnapshot{}, err
			}
			if stopErr := s.stopLocked(context.Background()); stopErr != nil {
				return AppSnapshot{}, errors.Join(err, stopErr)
			}
			if commitErr := commit(); commitErr != nil {
				return AppSnapshot{}, errors.Join(err, commitErr)
			}
			s.reconcileSubscriptionFiles(prev, updated)
			s.reconcileUserinfoCacheLocked(next, snap)
			s.clearNetworkOverview()
			s.bumpSubscriptionRevision()
			s.notifyDesktop()
			s.notifySettingsChanged(next)
			return AppSnapshot{}, fmt.Errorf("已删除订阅，切换至下一订阅失败，代理已停止：%w", err)
		}
		s.recordAcceptedSubscriptionMetadata(updated)
		s.reconcileSubscriptionFiles(prev, updated)
		s.reconcileUserinfoCacheLocked(next, snap)
		s.clearNetworkOverview()
		s.bumpSubscriptionRevision()
	default:
		if err := commit(); err != nil {
			return AppSnapshot{}, err
		}
		s.reconcileSubscriptionFiles(prev, updated)
		s.reconcileUserinfoCacheLocked(next, snap)
	}
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}
