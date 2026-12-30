package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var rawSubscription = regexp.MustCompile("^subscription-cache-[a-f0-9]{64}[.]yaml$")
var generatedProvider = regexp.MustCompile("^provider-[a-f0-9]{64}[.]txt$")
var scopedProvider = regexp.MustCompile("^youyu-[a-f0-9]{64}[.](yaml|mrs|txt)$")

type cleanupMode uint8

const (
	cleanupCommitted cleanupMode = iota
	preserveRollback
	cleanupAtLaunch
)

// A previous process may have exited between committing the source list
// and removing the discarded credentials. Only sweep after all owners are known.
func (s *Service) recoverSubscriptionStorage(st AppSettings) {
	if !s.hasCloudMigrationMarker() {
		if active, source, _, _ := readLegacyCloudState(s.opts.DataDir); active && source != "" || s.settings.legacyRemoteURL() != "" {
			return
		}
	}
	s.reconcileUserinfoCacheLocked(st)
	s.pruneSubscriptionState(st)
	if err := s.mihomo.pruneSubscriptionFiles(AppSettings{}, st, cleanupAtLaunch); err != nil {
		s.logs.Append("旧订阅缓存未能完全清理，将重试")
	}
}

// Only a completed settings transaction decides which sources are still owned.
func (s *Service) finishProfileEdit(before, after AppSettings, activeChanged bool) {
	if !profilesEqual(before.Subscriptions, after.Subscriptions) {
		s.pruneSubscriptionState(after)
		s.reconcileSubscriptionFiles(before, after)
		s.reconcileUserinfoCacheLocked(after)
	}
	if activeChanged {
		s.subscriptionUpdated(true)
	}
}

func (s *Service) reconcileSubscriptionFiles(before, after AppSettings) {
	if err := s.mihomo.pruneSubscriptions(before, after); err != nil {
		s.logs.Append("旧订阅缓存未能完全清理，将重试")
	}
}

func (s *Service) pruneSubscriptionState(st AppSettings) {
	if err := s.cleanSubscriptionHistory(st); err != nil {
		s.logs.Append("旧订阅版本未能完整清理，将重试")
	}
	if err := s.traffic.retainSubscriptions(st.Subscriptions); err != nil {
		s.logs.Append("旧订阅流量未能完整清理，将重试")
	}
}

func (s *Service) retrySubscriptionCleanup() {
	if s.mihomo.pendingRemoval != nil {
		if st, err := s.CurrentSettings(); err == nil {
			s.reconcileSubscriptionFiles(AppSettings{}, st)
		}
	}
}

func (s *Service) discardSubscriptionCandidate(candidate AppSettings, mode cleanupMode) {
	if saved, err := s.CurrentSettings(); err == nil {
		if err = s.mihomo.pruneSubscriptionFiles(candidate, saved, mode); err != nil {
			s.logs.Append("未生效的订阅缓存暂未清理，将重试")
		}
	}
}

func (s *Service) reloadSubscription(ctx context.Context, st AppSettings, source subscriptionSource, commit func() error, response *subscriptionResponse) error {
	if commit != nil && s.mihomo.profileChanged(st.ActiveSubscriptionID) {
		save := commit
		commit = func() error {
			// Dial samples are paused and the old profile still owns the history.
			s.checkpointQuality(true)
			return save()
		}
	}
	if err := s.mihomo.reload(ctx, st, source, commit, response); err != nil {
		s.discardSubscriptionCandidate(st, preserveRollback)
		if s.mihomo.uncertainConfig {
			return errors.Join(err, s.stopLocked(context.Background()))
		}
		return err
	}
	return nil
}

func subscriptionFiles(st AppSettings) map[string]string {
	files := make(map[string]string)
	add := func(address string) {
		if address = strings.TrimSpace(address); address != "" {
			files[subscriptionCacheName(address)] = address
		}
	}
	add(st.LocalSubscriptionURL)
	for _, p := range st.Subscriptions {
		switch p.Kind {
		case "manual":
			files[fmt.Sprintf("provider-%x.txt", sha256.Sum256([]byte(strings.TrimSpace(p.NodeLinks))))] = ""
		case "yaml":
			add("yaml:" + p.ID)
		default:
			add(p.URL)
		}
	}
	return files
}

func (m *MihomoProcess) pruneSubscriptions(before, after AppSettings) error {
	return m.pruneSubscriptionFiles(before, after, cleanupCommitted)
}

// Called under lifecycleMu. Never unlink an active rollback image, including when
// the response to the rollback request was lost and the active image is unknown.
func (m *MihomoProcess) pruneSubscriptionFiles(before, after AppSettings, mode cleanupMode) error {
	keep := subscriptionFiles(after)
	remove := m.pendingRemoval
	if remove == nil {
		remove = make(map[string]bool)
	}
	for name, address := range subscriptionFiles(before) {
		if address != "" {
			remove[name] = true
		}
	}
	for name := range keep {
		delete(remove, name)
	}
	m.pendingRemoval = remove
	m.mu.Lock()
	live, stopping, loaded := m.cmd != nil, m.stopping, m.loadedSubURL
	if !live {
		m.uncertainConfig = false
	}
	if !live && mode != preserveRollback {
		remove["config.yaml"] = true
	}
	if live && (stopping || m.uncertainConfig || remove[subscriptionCacheName(loaded)]) {
		m.mu.Unlock()
		return nil
	}
	if rec := m.acceptedConfig; rec != nil && remove[filepath.Base(rec.cachePath)] {
		m.acceptedConfig = nil
	}
	if remove[filepath.Base(m.lastFetchPath)] {
		m.lastFetchPath = ""
	}
	if meta := m.lastAcceptedMeta; meta != nil && remove[subscriptionCacheName(meta.sourceKey)] {
		m.lastAcceptedMeta = nil
	}
	m.mu.Unlock()

	dir := m.workDir()
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		m.pendingRemoval = nil
		return nil
	}
	if err != nil || !info.IsDir() {
		return errors.New("订阅缓存目录不可用")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var current []byte
	needConfig := live || mode == preserveRollback
	if needConfig {
		delete(remove, "config.yaml")
	}

	derived := make(map[string]bool)
	sizes := make(map[int64]bool)
	var failures error
	var scoped bool
	for _, sub := range []string{".", "providers", "rule-providers"} {
		stat, e := root.Lstat(sub)
		if errors.Is(e, os.ErrNotExist) || e == nil && !stat.IsDir() {
			continue
		}
		if e != nil {
			failures = errors.Join(failures, e)
			continue
		}
		folder, e := root.Open(sub)
		if e != nil {
			failures = errors.Join(failures, e)
			continue
		}
		entries, e := folder.ReadDir(-1)
		folder.Close()
		if e != nil {
			failures = errors.Join(failures, e)
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.Type().IsRegular() {
				continue
			}
			if mode == cleanupAtLaunch && !live && sub == "." && rawSubscription.MatchString(name) {
				if _, owned := keep[name]; !owned {
					remove[name] = true
				}
				continue
			}
			if (sub == "." && !generatedProvider.MatchString(name)) ||
				(sub != "." && !scopedProvider.MatchString(name)) || (sub == "providers" && !strings.HasSuffix(name, ".yaml")) {
				continue
			}
			if needConfig {
				current, err = regularFile(filepath.Join(dir, "config.yaml"), maxSubscriptionBody)
				if err != nil && (live || !errors.Is(err, os.ErrNotExist)) {
					return err
				}
				needConfig = false
			}
			path := filepath.Join(sub, name)
			if _, ok := keep[path]; ok || bytes.Contains(current, []byte(name)) {
				delete(remove, path)
				continue
			}
			if sub == "." {
				info, e := entry.Info()
				if e != nil {
					failures = errors.Join(failures, e)
					continue
				}
				sizes[info.Size()] = true
			} else {
				scoped = true
			}
			derived[path] = true
		}
	}

	// A saved URL can supply the same node list as a manual profile. Scoped
	// paths are computed by the renderer, never taken from untrusted YAML.
	for name, source := range keep {
		if len(derived) == 0 || source == "" {
			continue
		}
		stat, e := root.Lstat(name)
		if errors.Is(e, os.ErrNotExist) || e == nil && (!stat.Mode().IsRegular() || !scoped && !sizes[stat.Size()]) {
			continue
		}
		raw, e := regularFile(filepath.Join(dir, name), maxSubscriptionBody)
		if e != nil {
			failures = errors.Join(failures, e)
			clear(derived)
			break
		}
		delete(derived, fmt.Sprintf("provider-%x.txt", sha256.Sum256(raw)))
		if scoped {
			cfg := parseSubscription(raw)
			scopeProxyProviders(cfg, source, "")
			scopeRuleProviders(cfg, source)
			for _, key := range []string{"proxy-providers", "rule-providers"} {
				providers, _ := cfg[key].(map[string]any)
				for _, value := range providers {
					provider, _ := value.(map[string]any)
					delete(derived, filepath.Clean(stringField(provider["path"])))
				}
			}
		}
	}

	for path := range remove {
		derived[path] = true
	}
	for path := range derived {
		stat, e := root.Lstat(path)
		if e == nil && stat.Mode().IsRegular() {
			e = root.Remove(path)
		}
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			failures = errors.Join(failures, e)
		} else {
			delete(remove, path)
		}
	}
	if failures == nil {
		m.pendingRemoval = nil
	}
	return failures
}
