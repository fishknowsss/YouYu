package install

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

// The helper was a copy of the installed YouYu.exe. These are the exact
// entry images from the verified Windows releases, not installer hashes.
var historicalHelpers = map[int64]struct {
	version int
	digest  string
}{
	20054528: {9, "9836c0e08df58627d4c09525855e8fbe42a98e5fa050ae5eaacf88bf947668df"},
	20201472: {10, "f28c8943048822e517e6c4d1dda71eae974e07fb1eed315b22ecfcd41e562310"},
	20249600: {11, "bb17a163828415fa4f8c4b9dcdccaf61fb912ce6f41df3bfce8aebed3b6bc17c"},
}

func isCleanupImage(f *os.File, reference string, retired bool) bool {
	if retired {
		return matchesHelperImage(f, reference, 11)
	}
	return matchesHelperImage(f, reference, 9)
}

func isContentWorker(f *os.File, reference string) bool {
	return matchesHelperImage(f, reference, 10)
}

func matchesHelperImage(f *os.File, reference string, firstVersion int) bool {
	candidate, err := f.Stat()
	if err != nil || candidate.Size() <= 0 || candidate.Size() > 256<<20 {
		return false
	}
	hash := func(file *os.File) string {
		h := sha256.New()
		n, e := io.Copy(h, io.NewSectionReader(file, 0, candidate.Size()))
		if e != nil || n != candidate.Size() {
			return ""
		}
		return hex.EncodeToString(h.Sum(nil))
	}
	var digest string
	if old, ok := historicalHelpers[candidate.Size()]; ok {
		digest = hash(f)
		if digest == old.digest {
			return old.version >= firstVersion
		}
	}
	if reference == "" {
		return false
	}
	live, err := openCleanupFile(reference, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE)
	if err != nil {
		return false
	}
	defer live.Close()
	info, err := live.Stat()
	if err != nil || info.Size() != candidate.Size() || os.SameFile(candidate, info) {
		return false
	}
	if digest == "" {
		digest = hash(f)
	}
	return digest != "" && digest == hash(live)
}

func sweepRetiredHelper(stage, reference string) {
	suffix, ok := strings.CutPrefix(filepath.Base(stage), cleanupPrefix)
	if !ok {
		return
	}
	if len(suffix) != 32 {
		// Through 2.4.8 MkdirTemp used a decimal uint32. Those folders
		// never held a helper, and may still contain the original app.
		n, err := strconv.ParseUint(suffix, 10, 32)
		if err == nil && strconv.FormatUint(n, 10) == suffix {
			sweepKnownStage(stage, nil)
		}
		return
	}
	if validCleanupStage(stage) {
		sweepKnownStage(stage, func(name string, f *os.File) bool {
			return (name == "cleanup.exe" || name == retiredHelper) && isCleanupImage(f, reference, name == retiredHelper)
		})
	}
}

// Pin every parent component against redirection while resolving a child by
// name. Before unlinking use the same handles that were inspected and hashed.
func sweepKnownStage(stage string, allow func(name string, f *os.File) bool) {
	if !filepath.IsAbs(stage) || len(filepath.VolumeName(stage)) != 2 || filepath.Clean(stage) != stage || len(stage) <= 3 {
		return
	}
	for i := 3; i < len(stage); i++ {
		if !os.IsPathSeparator(stage[i]) {
			continue
		}
		pin, err := pinCleanupStage(stage[:i])
		if err != nil {
			return
		}
		defer windows.CloseHandle(pin)
	}
	h, err := openCleanupStage(stage, windows.READ_CONTROL|windows.FILE_LIST_DIRECTORY|windows.DELETE)
	if err != nil {
		return
	}
	dir := os.NewFile(uintptr(h), stage)
	defer dir.Close()
	if !trustedEntry(stage, dir) {
		return
	}
	entries, err := dir.ReadDir(2)
	if (err != nil && !errors.Is(err, io.EOF)) || len(entries) > 1 {
		return
	}
	if len(entries) == 1 {
		name := entries[0].Name()
		if allow == nil || !filepath.IsLocal(name) || entries[0].IsDir() || !dropStageFile(dir, name, allow) {
			return
		}
	}
	if !trustedEntry(stage, dir) {
		return
	}
	remove := byte(1)
	_ = windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &remove, 1)
}

func dropStageFile(dir *os.File, name string, allow func(string, *os.File) bool) bool {
	path := filepath.Join(dir.Name(), name)
	f, err := openCleanupFile(path, windows.GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ)
	if err != nil {
		return false
	}
	defer f.Close()
	if !trustedEntry(path, f) || !allow(name, f) {
		return false
	}
	// Re-enumerate the pinned folder after hashing, without following a
	// second path lookup or reusing the previous enumeration cursor.
	var h windows.Handle
	process := windows.CurrentProcess()
	if windows.DuplicateHandle(process, windows.Handle(dir.Fd()), process, &h, 0, false, windows.DUPLICATE_SAME_ACCESS) != nil {
		return false
	}
	again := os.NewFile(uintptr(h), dir.Name())
	defer again.Close()
	entries, err := again.ReadDir(2)
	if err != nil || len(entries) != 1 || entries[0].Name() != name || !trustedEntry(dir.Name(), dir) || !trustedEntry(path, f) {
		return false
	}
	return unlinkCleanupFile(f) == nil
}
