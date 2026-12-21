package biz

import (
	"context"
	"errors"
	"path/filepath"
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
	proxyURL := ""
	if reader, ok := s.platform.(systemProxyReader); ok {
		proxyURL, _ = reader.SystemProxyURL(ctx)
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
		address := s.mihomo.LoadedSubscriptionURL()
		if address == "" || settings.SubscriptionURL != address {
			return errors.New("订阅已变化，请先刷新")
		}
		response, err = s.fetchSubscriptionLocked(ctx, address)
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
		if settings.SubscriptionURL != address {
			return context.Canceled
		}
	}
	if err = s.mihomo.reloadWithResponse(ctx, settings, snap.Config, refreshSubscription, nil, response); err != nil {
		return err
	}
	s.bumpSubscriptionRevision()
	return nil
}
