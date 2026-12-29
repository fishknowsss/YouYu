package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

const abandonedDownloadAge = 10 * time.Minute

// Resolve only the system temp root. The resume cache and each private
// staging directory must still pass their own no-reparse checks.
func UpdateTempDir() (string, error) {
	dir, err := os.Open(os.TempDir())
	if err != nil {
		return "", err
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(dir.Fd()), &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		return "", errCleanupIdentity
	}
	root := strings.TrimPrefix(windows.UTF16ToString(buf[:n]), `\\?\`)
	if !filepath.IsAbs(root) || len(filepath.VolumeName(root)) != 2 || !sameDirectory(root, info) {
		return "", errCleanupIdentity
	}
	return root, nil
}

func openStageRoot(dir string) (*os.File, error) {
	h, err := openCleanupStage(dir, windows.FILE_LIST_DIRECTORY)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), dir), nil
}

// A completed installer may have a different version from the current image.
// These are whole EXE digests from the verified release archives.
func knownInstaller(name string, f *os.File) bool {
	var size int64
	var digest string
	switch name {
	case "YouYu-2.4.9-x64.exe":
		size, digest = 34856960, "8825554bd90a149403fe6cace345fa763e8e01e8344606427e5ce0e2f06f437a"
	case "YouYu-2.4.10-x64.exe":
		size, digest = 29704704, "83157526e23bede837159cf8d50d8421a953614b6bc2d8ec3d3ac83e260a2ebd"
	case "YouYu-2.4.11-x64.exe":
		size, digest = 29726208, "84e1625fbffb67b9770066dd6db697e8b90891132c43338641ae53ca5beb07e4"
	default:
		return false
	}
	if info, err := f.Stat(); err != nil || info.Size() != size {
		return false
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	return err == nil && n == size && hex.EncodeToString(h.Sum(nil)) == digest
}

func scanDownloads(ctx context.Context, active, reference string, minAge time.Duration) bool {
	root, err := UpdateTempDir()
	if err != nil {
		return false
	}
	cutoff := time.Now().Add(-minAge)
	return visitStages(ctx, root, isOwnedUpdateTempDir, func(dir string) {
		if active != "" && samePath(dir, filepath.Dir(active)) {
			return
		}
		if minAge > 0 {
			if info, err := os.Lstat(dir); err != nil || info.ModTime().After(cutoff) {
				return
			}
		}
		private := privateSuffix(strings.TrimPrefix(filepath.Base(dir), updateStagePrefix))
		sweepKnownStage(dir, func(name string, f *os.File) bool {
			if !private {
				return knownInstaller(name, f)
			}
			v, ok := strings.CutPrefix(name, "YouYu-")
			if !ok {
				return false
			}
			v, ok = strings.CutSuffix(v, "-x64.exe")
			return ok && bundle.DesktopVersion(v) && bundle.Newer(v, "2.4.10") && isContentWorker(f, reference)
		})
	})
}

func cleanStaleDownloads(active, reference string, minAge time.Duration) {
	scanDownloads(context.Background(), active, reference, minAge)
}

// Resolve the live parent before the child acknowledges startup. If another
// file takes that name while waiting, leave both it and its directory alone.
func completedDownload(path, version string) func() {
	dir := filepath.Dir(path)
	if !bundle.DesktopVersion(version) || filepath.Base(path) != "YouYu-"+version+"-x64.exe" || !isOwnedUpdateTempDir(filepath.Base(dir)) || !samePath(filepath.Dir(dir), os.TempDir()) {
		return nil
	}
	root, e := openStageRoot(dir)
	if e != nil {
		return nil
	}
	defer root.Close()
	file, e := openCleanupFile(path, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE)
	if e != nil {
		return nil
	}
	defer file.Close()
	parent, e := root.Stat()
	entry, err := file.Stat()
	if e != nil || err != nil {
		return nil
	}
	return func() {
		deadline := time.Now().Add(4 * time.Second)
		if retryCleanup(deadline, func() error { return RemoveUpdateArtifact(path, entry) }) == nil {
			_ = retryCleanup(deadline, func() error { return RemoveUpdateArtifact(dir, parent) })
		}
	}
}

func startupSweep(ctx context.Context, w windowsLocation) bool {
	unlock, err := tryLock()
	if err != nil {
		return true
	}
	defer unlock()
	if ok, err := w.ownsRegistration(); err != nil || !ok {
		return false
	}
	budget, stop := context.WithTimeout(ctx, 500*time.Millisecond)
	defer stop()
	retry := scanStaging(budget, filepath.Dir(w.dir), "")
	return scanDownloads(budget, "", w.exe(), abandonedDownloadAge) || retry
}

// One idle pass. Retry contention without a resident polling task.
func SweepAfterLaunch(ctx context.Context) {
	w, e := location()
	if e != nil || !IsInstalled() {
		return
	}
	for _, delay := range []time.Duration{3 * time.Second, 15 * time.Second, time.Minute} {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if !startupSweep(ctx, w) {
			return
		}
	}
}

// RemoveUpdateArtifact only unlinks a file created by this download, or the
// download directory itself when empty. Never remove an unexpected sibling.
func RemoveUpdateArtifact(path string, created os.FileInfo) error {
	if created == nil {
		return errCleanupIdentity
	}
	folder := path
	if !created.IsDir() {
		folder = filepath.Dir(path)
	}
	if !isOwnedUpdateTempDir(filepath.Base(folder)) || !samePath(filepath.Dir(folder), os.TempDir()) {
		return errCleanupIdentity
	}
	var f *os.File
	if created.IsDir() {
		h, err := openCleanupStage(path, windows.READ_CONTROL|windows.DELETE)
		if err != nil {
			return err
		}
		f = os.NewFile(uintptr(h), path)
	} else {
		h, err := pinCleanupStage(folder)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(h)
		f, err = openCleanupFile(path, windows.GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ)
		if err != nil {
			return err
		}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, created) || !checkEntry(path, f, true) {
		return errCleanupIdentity
	}
	if created.IsDir() {
		remove := byte(1)
		return windows.SetFileInformationByHandle(windows.Handle(f.Fd()), windows.FileDispositionInfo, &remove, 1)
	}
	if info.Size() != created.Size() || !info.ModTime().Equal(created.ModTime()) {
		return errCleanupIdentity
	}
	return unlinkCleanupFile(f)
}
