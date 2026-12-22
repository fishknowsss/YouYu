package install

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// resolveSafeUserDataDir validates that the target user data directory is an
// absolute, non-reparse-point directory named "YouYu" directly under configDir.
// If the target directory does not exist, it returns ("", nil) to allow a
// silent skip.
func resolveSafeUserDataDir(configDir string) (string, error) {
	if configDir == "" || !filepath.IsAbs(configDir) {
		return "", errors.New("用户配置目录路径无效")
	}
	base := filepath.Clean(configDir)
	if filepath.Dir(base) == base {
		return "", errors.New("拒绝清理根目录下的路径")
	}
	baseInfo, err := os.Lstat(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if !baseInfo.IsDir() || isReparsePoint(base, baseInfo) {
		return "", errors.New("用户配置目录不是有效的本地文件夹")
	}
	target := filepath.Join(base, "YouYu")
	if !filepath.IsAbs(target) || filepath.Base(target) != "YouYu" || filepath.Dir(target) != base {
		return "", errors.New("目标数据目录路径校验失败")
	}
	targetInfo, err := os.Lstat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if !targetInfo.IsDir() || isReparsePoint(target, targetInfo) {
		return "", errors.New("目标数据目录是符号链接或非文件夹，已跳过清理")
	}
	return target, nil
}

func removeUserData(configDir string) error {
	target, err := resolveSafeUserDataDir(configDir)
	if err != nil || target == "" {
		return err
	}
	return removeAllWithRetry(target)
}

func removeUserDataDirs(dirs ...string) error {
	var errs []error
	seen := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		cleaned := filepath.Clean(dir)
		duplicate := false
		for _, prev := range seen {
			if (runtime.GOOS == "windows" && strings.EqualFold(prev, cleaned)) || prev == cleaned {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		seen = append(seen, cleaned)
		if err := removeUserData(dir); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func removeCurrentUserData() error {
	var errs []error
	var dirs []string
	if configDir, err := os.UserConfigDir(); err != nil {
		errs = append(errs, err)
	} else {
		dirs = append(dirs, configDir)
	}
	if runtime.GOOS == "windows" {
		if cacheDir, err := os.UserCacheDir(); err != nil {
			errs = append(errs, err)
		} else {
			dirs = append(dirs, cacheDir)
		}
	}
	if err := removeUserDataDirs(dirs...); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
