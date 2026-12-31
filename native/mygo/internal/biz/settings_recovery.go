package biz

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const maxSettingsSize = 128 << 20

func readRecoveryFile(path string, limit int64) ([]byte, error) {
	data, err := regularFile(path, limit)
	for _, delay := range atomicRenameDelays {
		if !isRecoveryFileBusy(err) {
			break
		}
		time.Sleep(delay)
		data, err = regularFile(path, limit)
	}
	return data, err
}

// An independent mirror survives damage to the primary inode. The primary
// remains the commit point, including after an interrupted mirror replacement.
func (s *SettingsStore) readRecoverable() (persistedSettings, int, bool, error) {
	data, err := readRecoveryFile(s.filePath, maxSettingsSize)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return persistedSettings{}, 0, false, err
	}
	p, version, primaryErr := decodeSettings(data)
	if errors.Is(primaryErr, errNewerProfile) {
		return p, version, false, primaryErr
	}
	mirror, mirrorErr := readRecoveryFile(s.filePath+".recovery", maxSettingsSize)
	if isRecoveryFileBusy(mirrorErr) {
		if primaryErr == nil {
			// A locked backup may belong to a newer version. Check before writing.
			s.mirrorUnchecked = true
			return p, version, false, nil
		}
		return p, version, false, mirrorErr
	}
	if primaryErr == nil {
		if !bytes.Equal(data, mirror) {
			if _, _, e := decodeSettings(mirror); errors.Is(e, errNewerProfile) {
				return p, version, false, e
			}
			s.mirrorNeeded = true
		}
		return p, version, false, nil
	}
	if missing && errors.Is(mirrorErr, os.ErrNotExist) {
		return p, version, false, os.ErrNotExist
	}
	recovered, ver, backupErr := decodeSettings(mirror)
	if mirrorErr != nil || backupErr != nil {
		if errors.Is(backupErr, errNewerProfile) {
			return p, version, false, backupErr
		}
		return p, version, false, primaryErr
	}
	if !missing {
		if err := os.Link(s.filePath, s.filePath+".damaged-"+randomHex(6)); err != nil {
			return p, version, false, primaryErr
		}
	}
	return recovered, ver, true, nil
}

// v2.4 and earlier kept local YAML originals in the same directory and
// namespace as replaceable downloads. With no settings neither their names
// nor their owners can be reconstructed. Preserve them before a fresh start.
func preserveUnclaimedSubscriptions(dir string) error {
	sources, err := os.ReadDir(filepath.Join(dir, "subscriptions"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range sources {
		if subscriptionArtifact.MatchString(e.Name()) {
			return errors.New("设置文件与备份均缺失，已保留本地订阅。请先还原设置")
		}
	}
	work := filepath.Join(dir, "mihomo")
	entries, err := os.ReadDir(work)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	root := filepath.Join(dir, "unclaimed-subscriptions")
	for _, e := range entries {
		if !rawSubscription.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		data, err := regularFile(filepath.Join(work, e.Name()), maxSubscriptionBody)
		if err != nil {
			return err
		}
		if err = writeFileAtomic(filepath.Join(root, e.Name()), data); err != nil {
			return err
		}
	}
	quota, err := regularFile(filepath.Join(dir, subscriptionUserinfoCacheFile), 256<<10)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(root, subscriptionUserinfoCacheFile), quota)
}
