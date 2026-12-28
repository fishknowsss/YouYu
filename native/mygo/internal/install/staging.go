package install

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Keep the parent stable while resolving child names. Never descend into a
// directory based on its prefix alone, even when cleaning after uninstall.
func visitStages(ctx context.Context, parent string, match func(string) bool, visit func(string)) bool {
	if !filepath.IsAbs(parent) {
		return false
	}
	dir, err := openStageRoot(parent)
	if err != nil {
		return false
	}
	defer dir.Close()
	retry := false
	for {
		entries, e := dir.ReadDir(128)
		for _, entry := range entries {
			if ctx.Err() != nil {
				return true
			}
			if !entry.IsDir() || !match(entry.Name()) {
				continue
			}
			path := filepath.Join(parent, entry.Name())
			info, err := os.Lstat(path)
			if err != nil || !info.IsDir() || isReparsePoint(path, info) {
				continue
			}
			visit(path)
			if _, err := os.Lstat(path); err == nil {
				retry = true
			}
		}
		if errors.Is(e, io.EOF) {
			return retry
		}
		if e != nil {
			return true
		}
	}
}

func scanStaging(ctx context.Context, parent, exclude string) bool {
	source := "YouYu"
	if exclude != "" {
		source = exclude
	}
	reference := filepath.Join(parent, source, "YouYu.exe")
	return visitStages(ctx, parent, func(name string) bool { return isOwnedStagingArtifact(name, exclude) }, func(path string) {
		if strings.HasPrefix(filepath.Base(path), cleanupPrefix) {
			sweepRetiredHelper(path, reference)
		} else {
			sweepKnownStage(path, nil)
		}
	})
}

func cleanStaleStagingDirs(parent, exclude string) {
	scanStaging(context.Background(), parent, exclude)
}
