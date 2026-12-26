package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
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
	if err = s.reloadSubscription(ctx, settings, nil, refreshSubscription, nil, response); err != nil {
		return err
	}
	s.recordAcceptedSubscriptionMetadata(settings)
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
		return normalizeSettings(merged, currentSettingsVersion), nil
	}, nil)
	return updated, err
}

func (s *Service) saveSubscriptionProfile(ctx context.Context, in SubscriptionProfileInput) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.cancelAutomatic()

	if err := s.checkMutation(); err != nil {
		return AppSnapshot{}, err
	}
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
			sum := sha256.Sum256(yamlBytes)
			yamlHash = hex.EncodeToString(sum[:])
			nodeCount = countParsedNodes(parsed)
		} else if strings.TrimSpace(in.ID) == "" {
			return AppSnapshot{}, errors.New("请选择有效的本地 YAML 配置文件")
		}
	default:
		return AppSnapshot{}, errors.New("订阅类型无效")
	}

	var prev, next AppSettings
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
		if next.ActiveSubscriptionID == profile.ID {
			if profile.Kind == "url" {
				next.LocalSubscriptionURL = profile.URL
			} else {
				next.LocalSubscriptionURL = ""
			}
		}
		next = normalizeSettings(next, currentSettingsVersion)
		prev = before
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}

	savedProfileID := origID
	if savedProfileID == "" {
		savedProfileID = newID
	}
	wasRunning := s.isRunning()
	subChanged := prev.EffectiveSourceFingerprint() != next.EffectiveSourceFingerprint()
	var response *subscriptionResponse
	var err error
	if kind == "yaml" && len(yamlBytes) > 0 && next.ActiveSubscriptionID == savedProfileID {
		response = &subscriptionResponse{body: yamlBytes}
	}
	if wasRunning && subChanged && next.ManualNodeLinks() == "" && next.LocalYAMLID() == "" && next.SubscriptionURL != "" {
		firstFP, address := prev.EffectiveSourceFingerprint(), next.SubscriptionURL
		response, err = s.fetchSubscriptionLocked(ctx, address, next.ActiveAllowLocal())
		if err != nil {
			return AppSnapshot{}, err
		}
		if !s.isRunning() || s.closing.Load() {
			return AppSnapshot{}, context.Canceled
		}
		if err = plan(); err != nil {
			return AppSnapshot{}, err
		}
		if prev.EffectiveSourceFingerprint() != firstFP || next.SubscriptionURL != address {
			return AppSnapshot{}, context.Canceled
		}
		s.cancelAutomatic()
	}

	commit := func() error {
		if kind == "yaml" && len(yamlBytes) > 0 && !(wasRunning && subChanged && next.ActiveSubscriptionID == savedProfileID) {
			yamlPath := filepath.Join(s.mihomo.workDir(), subscriptionCacheName("yaml:"+savedProfileID))
			if err := os.MkdirAll(s.mihomo.workDir(), 0700); err != nil {
				return err
			}
			if err := writeFileAtomic(yamlPath, yamlBytes); err != nil {
				return err
			}
		}
		updated, err := s.commitSubscriptionSettings(next)
		if err == nil {
			next = updated
		}
		return err
	}
	if wasRunning && subChanged {
		source := refreshSubscription
		if next.ManualNodeLinks() != "" || next.LocalYAMLID() != "" {
			source = currentSubscription
		}
		err = s.reloadSubscription(ctx, next, nil, source, commit, response)
		if err != nil {
			return AppSnapshot{}, err
		}
		s.recordAcceptedSubscriptionMetadata(next)
		s.reconcileSubscriptionFiles(prev, next)
		s.reconcileUserinfoCacheLocked(next)
		s.clearNetworkOverview()
		s.bumpSubscriptionRevision()
	} else {
		if err = commit(); err != nil {
			return AppSnapshot{}, err
		}
		s.reconcileSubscriptionFiles(prev, next)
		s.reconcileUserinfoCacheLocked(next)
	}
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}

func (s *Service) selectSubscriptionProfile(ctx context.Context, id string) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.cancelAutomatic()

	if err := s.checkMutation(); err != nil {
		return AppSnapshot{}, err
	}
	id = strings.TrimSpace(id)
	var prev, next AppSettings
	plan := func() error {
		before, err := s.settings.Read()
		if err != nil {
			return err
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
		prev = before
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}

	wasRunning := s.isRunning()
	subChanged := prev.EffectiveSourceFingerprint() != next.EffectiveSourceFingerprint()
	var response *subscriptionResponse
	var err error
	if wasRunning && subChanged && next.ManualNodeLinks() == "" && next.LocalYAMLID() == "" && next.SubscriptionURL != "" {
		firstFP, address := prev.EffectiveSourceFingerprint(), next.SubscriptionURL
		response, err = s.fetchSubscriptionLocked(ctx, address, next.ActiveAllowLocal())
		if err != nil {
			return AppSnapshot{}, err
		}
		if !s.isRunning() || s.closing.Load() {
			return AppSnapshot{}, context.Canceled
		}
		if err = plan(); err != nil {
			return AppSnapshot{}, err
		}
		if prev.EffectiveSourceFingerprint() != firstFP || next.SubscriptionURL != address {
			return AppSnapshot{}, context.Canceled
		}
		s.cancelAutomatic()
	}

	commit := func() error {
		updated, err := s.commitSubscriptionSettings(next)
		if err == nil {
			next = updated
		}
		return err
	}
	if wasRunning && subChanged {
		source := refreshSubscription
		if next.ManualNodeLinks() != "" || next.LocalYAMLID() != "" {
			source = currentSubscription
		}
		err = s.reloadSubscription(ctx, next, nil, source, commit, response)
		if err != nil {
			return AppSnapshot{}, err
		}
		s.recordAcceptedSubscriptionMetadata(next)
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
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.cancelAutomatic()

	if err := s.checkMutation(); err != nil {
		return AppSnapshot{}, err
	}
	id = strings.TrimSpace(id)
	var prev, next AppSettings
	plan := func() error {
		before, err := s.settings.Read()
		if err != nil {
			return err
		}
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
		prev = before
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}

	wasRunning := s.isRunning()
	subChanged := prev.EffectiveSourceFingerprint() != next.EffectiveSourceFingerprint()
	var response *subscriptionResponse
	var fetchErr error
	if wasRunning && subChanged && next.HasActiveSource() && next.ManualNodeLinks() == "" && next.LocalYAMLID() == "" && next.SubscriptionURL != "" {
		cache := filepath.Join(s.mihomo.workDir(), subscriptionCacheName(next.EffectiveSourceKey()))
		if _, cacheErr := regularFile(cache, maxSubscriptionBody); cacheErr != nil {
			firstFP, address := prev.EffectiveSourceFingerprint(), next.SubscriptionURL
			response, fetchErr = s.fetchSubscriptionLocked(ctx, address, next.ActiveAllowLocal())
			if err := ctx.Err(); err != nil {
				return AppSnapshot{}, err
			}
			if errors.Is(fetchErr, context.Canceled) {
				return AppSnapshot{}, context.Canceled
			}
			if !s.isRunning() || s.closing.Load() {
				return AppSnapshot{}, context.Canceled
			}
			if err := plan(); err != nil {
				return AppSnapshot{}, err
			}
			if prev.EffectiveSourceFingerprint() != firstFP || next.SubscriptionURL != address {
				return AppSnapshot{}, context.Canceled
			}
			s.cancelAutomatic()
			subChanged = prev.EffectiveSourceFingerprint() != next.EffectiveSourceFingerprint()
		}
	}

	commit := func() error {
		updated, err := s.commitSubscriptionSettings(next)
		if err == nil {
			next = updated
		}
		return err
	}
	switch {
	case wasRunning && subChanged && !next.HasActiveSource():
		if err := s.stopLocked(ctx); err != nil {
			return AppSnapshot{}, err
		}
		if err := commit(); err != nil {
			return AppSnapshot{}, err
		}
		s.reconcileSubscriptionFiles(prev, next)
		s.reconcileUserinfoCacheLocked(next)
		s.bumpSubscriptionRevision()
	case wasRunning && subChanged:
		var err error
		if fetchErr != nil {
			err = fetchErr
		} else {
			source := preferSavedSubscription
			if next.ManualNodeLinks() != "" || next.LocalYAMLID() != "" {
				source = currentSubscription
			}
			err = s.reloadSubscription(ctx, next, nil, source, commit, response)
		}
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) || s.checkMutation() != nil {
				return AppSnapshot{}, err
			}
			if stopErr := s.stopLocked(context.Background()); stopErr != nil {
				return AppSnapshot{}, errors.Join(err, stopErr)
			}
			if commitErr := commit(); commitErr != nil {
				return AppSnapshot{}, errors.Join(err, commitErr)
			}
			s.reconcileSubscriptionFiles(prev, next)
			s.reconcileUserinfoCacheLocked(next)
			s.clearNetworkOverview()
			s.bumpSubscriptionRevision()
			s.notifyDesktop()
			s.notifySettingsChanged(next)
			return AppSnapshot{}, fmt.Errorf("已删除订阅，切换至下一订阅失败，代理已停止：%w", err)
		}
		s.recordAcceptedSubscriptionMetadata(next)
		s.reconcileSubscriptionFiles(prev, next)
		s.reconcileUserinfoCacheLocked(next)
		s.clearNetworkOverview()
		s.bumpSubscriptionRevision()
	default:
		if err := commit(); err != nil {
			return AppSnapshot{}, err
		}
		s.reconcileSubscriptionFiles(prev, next)
		s.reconcileUserinfoCacheLocked(next)
	}
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}
