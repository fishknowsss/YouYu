package biz

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var generatedProvider = regexp.MustCompile("^provider-[a-f0-9]{64}[.]txt$")

// Called under opMu only after the new settings and live routes have committed.
func (s *Service) reconcileSubscriptionFiles(before, after AppSettings) {
	if err := s.mihomo.pruneSubscriptions(before, after); err != nil {
		s.logs.Append("旧订阅缓存未能完全清理")
	}
}

func subscriptionFiles(st AppSettings) map[string]bool {
	files := make(map[string]bool)
	for _, url := range []string{st.LocalSubscriptionURL, st.RemoteSubscriptionURL} {
		if strings.TrimSpace(url) != "" {
			files[subscriptionCacheName(url)] = true
		}
	}
	for _, p := range st.Subscriptions {
		if p.Kind == "manual" {
			files[fmt.Sprintf("provider-%x.txt", sha256.Sum256([]byte(strings.TrimSpace(p.NodeLinks))))] = true
		} else if p.URL != "" {
			files[subscriptionCacheName(p.URL)] = true
		}
	}
	return files
}

func (m *MihomoProcess) pruneSubscriptions(before, after AppSettings) error {
	remove, keep := subscriptionFiles(before), subscriptionFiles(after)
	for name := range keep {
		delete(remove, name)
	}
	if len(remove) == 0 {
		return nil
	}
	dir := m.workDir()
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() {
		return errors.New("订阅缓存目录不可用")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var live []byte
	if m.IsRunning() {
		live, err = regularFile(filepath.Join(dir, "config.yaml"), maxSubscriptionBody)
		if err != nil {
			return err
		}
		delete(remove, subscriptionCacheName(m.LoadedSubscriptionURL()))
	} else {
		remove["config.yaml"] = true
	}

	// Providers are derived from either manual links or a raw URL cache.
	// Keep shared content, including a provider referenced by the running core.
	providers := make(map[int64]bool)
	for _, entry := range entries {
		name := entry.Name()
		if !generatedProvider.MatchString(name) || !entry.Type().IsRegular() {
			continue
		}
		if keep[name] || bytes.Contains(live, []byte(name)) {
			delete(remove, name)
			continue
		}
		stat, err := entry.Info()
		if err != nil {
			return err
		}
		providers[stat.Size()] = true
		remove[name] = true
	}
	for _, entry := range entries {
		name := entry.Name()
		if len(providers) == 0 || !keep[name] || !strings.HasPrefix(name, "subscription-cache-") {
			continue
		}
		stat, err := entry.Info()
		if err != nil {
			return err
		}
		if !providers[stat.Size()] || !stat.Mode().IsRegular() {
			continue
		}
		data, err := regularFile(filepath.Join(dir, name), maxSubscriptionBody)
		if err != nil {
			return err
		}
		delete(remove, fmt.Sprintf("provider-%x.txt", sha256.Sum256(data)))
	}

	var failures error
	for _, entry := range entries {
		if remove[entry.Name()] && entry.Type().IsRegular() {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				failures = errors.Join(failures, err)
			}
		}
	}
	return failures
}
