package biz

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

// YAML may be the user's only copy. A replacement writes immutable bytes
// first; settings.json switches ownership by committing their digest.
func subscriptionDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func subscriptionPrefix(id string) string { return subscriptionDigest([]byte(id)) }
func subscriptionSourcePath(dataDir string, p SubscriptionProfile) string {
	digest := p.ContentHash
	if d, err := hex.DecodeString(digest); err != nil || len(d) != sha256.Size {
		digest = "invalid"
	}
	return filepath.Join(dataDir, "subscriptions", subscriptionPrefix(p.ID)+"."+digest+".source")
}
func saveSubscriptionYAML(dataDir string, p SubscriptionProfile, data []byte) error {
	if p.ID == "" || len(data) == 0 || len(data) > maxSubscriptionBody || subscriptionDigest(data) != p.ContentHash {
		return errors.New("订阅原文校验失败")
	}
	name := subscriptionSourcePath(dataDir, p)
	if saved, err := regularFile(name, maxSubscriptionBody); err == nil && bytes.Equal(data, saved) {
		return nil
	}
	if p.Kind == "url" && p.URL != "" {
		return copyCommitted(filepath.Join(dataDir, "mihomo", subscriptionCacheName(p.URL)), name, data)
	}
	return writeFileAtomic(name, data)
}

func readSubscriptionYAML(dataDir string, p SubscriptionProfile) ([]byte, error) {
	legacy := subscriptionCacheName("yaml:" + p.ID)
	for _, path := range []string{subscriptionSourcePath(dataDir, p), filepath.Join(dataDir, "mihomo", legacy), filepath.Join(dataDir, "unclaimed-subscriptions", legacy)} {
		data, err := regularFile(path, maxSubscriptionBody)
		if err == nil && subscriptionDigest(data) == p.ContentHash {
			return data, nil
		}
	}
	return nil, errors.New("本地 YAML 订阅文件缺失或与保存内容不符，请重新导入")
}

var subscriptionArtifact = regexp.MustCompile("^[a-f0-9]{64}([.][a-f0-9]{64}[.]source|[.]json)$")

func (s *Service) cleanSubscriptionHistory(st AppSettings) error {
	s.history.mu.Lock()
	defer s.history.mu.Unlock()
	dir := filepath.Join(s.opts.DataDir, "subscriptions")
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() {
		return errors.New("无法读取历史订阅目录")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	keep := make(map[string]bool)
	if h := s.history.active; h != nil {
		active := st.ActiveSubscription()
		if active == nil || subscriptionScope(*active) != h.Scope {
			s.history.active = nil
		}
	}
	for _, p := range st.Subscriptions {
		if p.ContentHash != "" {
			keep[filepath.Base(subscriptionSourcePath(s.opts.DataDir, p))] = true
		}
		path := historyPath(s.opts.DataDir, p.ID)
		h, err := loadHistory(path, subscriptionScope(p))
		if err != nil {
			// Unknown or newer indexes may still own valid user data.
			for _, file := range files {
				if len(file.Name()) >= 64 && file.Name()[:64] == subscriptionPrefix(p.ID) {
					keep[file.Name()] = true
				}
			}
			continue
		}
		if h.Current.Hash == "" {
			continue
		}
		keep[filepath.Base(path)] = true
		for _, hash := range []string{h.Current.Hash, h.Previous.Hash} {
			if hash != "" {
				p.ContentHash = hash
				keep[filepath.Base(subscriptionSourcePath(s.opts.DataDir, p))] = true
			}
		}
	}
	var failure error
	for _, e := range files {
		if !e.Type().IsRegular() || !subscriptionArtifact.MatchString(e.Name()) || keep[e.Name()] {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			failure = err
		}
	}
	return failure
}
