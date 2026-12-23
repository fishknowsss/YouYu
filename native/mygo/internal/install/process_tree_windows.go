//go:build windows

package install

import (
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type trackedProcess struct {
	pid      uint32
	handle   windows.Handle
	elevated bool
	name     string
}

func snapshotProcessNodes() ([]procNode, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var item windows.ProcessEntry32
	item.Size = uint32(unsafe.Sizeof(item))
	var nodes []procNode
	for err = windows.Process32First(snap, &item); err == nil; err = windows.Process32Next(snap, &item) {
		nodes = append(nodes, procNode{
			PID:       item.ProcessID,
			ParentPID: item.ParentProcessID,
			Threads:   item.Threads,
			ExeName:   windows.UTF16ToString(item.ExeFile[:]),
		})
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return nodes, nil
}

// captureDescendantTree snapshots all live descendants (children, grandchildren,
// e.g. msedgewebview2.exe crashpad-handler/GPU and mihomo.exe) of rootPIDs
// BEFORE the parent exits and orphans them. Callers must pass the returned
// slice to waitTrackedProcesses or closeTrackedProcesses before renaming dirs.
func captureDescendantTree(rootPIDs []uint32, selfPID uint32) []trackedProcess {
	if len(rootPIDs) == 0 {
		return nil
	}
	nodes, err := snapshotProcessNodes()
	if err != nil {
		return nil
	}
	seen := make(map[uint32]bool)
	var pids []uint32
	for _, root := range rootPIDs {
		for _, pid := range collectDescendantPIDs(root, selfPID, nodes, nil) {
			if !seen[pid] {
				seen[pid] = true
				pids = append(pids, pid)
			}
		}
	}
	if len(pids) == 0 {
		return nil
	}
	var mySession uint32
	hasMySession := windows.ProcessIdToSessionId(selfPID, &mySession) == nil
	out := make([]trackedProcess, 0, len(pids))
	for _, pid := range pids {
		if hasMySession {
			var s uint32
			if windows.ProcessIdToSessionId(pid, &s) == nil && s != mySession {
				continue
			}
		}
		h, imgPath, openErr := processHandle(pid)
		if openErr == nil {
			out = append(out, trackedProcess{pid: pid, handle: h, name: filepath.Base(imgPath)})
			continue
		}
		if errors.Is(openErr, windows.ERROR_ACCESS_DENIED) {
			out = append(out, trackedProcess{pid: pid, elevated: true})
		}
	}
	return out
}

func closeTrackedProcesses(procs []trackedProcess) {
	for i := range procs {
		if procs[i].handle != 0 {
			_ = windows.CloseHandle(procs[i].handle)
			procs[i].handle = 0
		}
	}
}

// waitTrackedProcesses waits until all captured descendants have exited or
// deadline expires, and always closes every held process handle before return.
func waitTrackedProcesses(procs []trackedProcess, deadline time.Time) {
	defer closeTrackedProcesses(procs)
	if len(procs) == 0 {
		return
	}
	var elevatedPIDs []uint32
	for i := range procs {
		if procs[i].handle != 0 {
			rem := uint32(max(0, time.Until(deadline).Milliseconds()))
			_, _ = windows.WaitForSingleObject(procs[i].handle, rem)
			_ = windows.CloseHandle(procs[i].handle)
			procs[i].handle = 0
		} else if procs[i].elevated {
			elevatedPIDs = append(elevatedPIDs, procs[i].pid)
		}
	}
	if len(elevatedPIDs) == 0 {
		return
	}
	for time.Now().Before(deadline) {
		nodes, err := snapshotProcessNodes()
		if err != nil {
			return
		}
		alive := make(map[uint32]bool, len(nodes))
		for _, n := range nodes {
			alive[n.PID] = true
		}
		stillAlive := false
		for _, pid := range elevatedPIDs {
			if alive[pid] {
				stillAlive = true
				break
			}
		}
		if !stillAlive {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func findProcessesInDir(dir string, selfPID uint32) []trackedProcess {
	if dir == "" {
		return nil
	}
	nodes, err := snapshotProcessNodes()
	if err != nil {
		return nil
	}
	var mySession uint32
	hasMySession := windows.ProcessIdToSessionId(selfPID, &mySession) == nil
	var out []trackedProcess
	for _, n := range nodes {
		if n.PID == 0 || n.PID == selfPID {
			continue
		}
		var procSession uint32
		hasProcSession := windows.ProcessIdToSessionId(n.PID, &procSession) == nil
		if hasMySession && hasProcSession && procSession != mySession {
			continue
		}
		h, imgPath, openErr := processHandle(n.PID)
		if openErr != nil {
			if errors.Is(openErr, windows.ERROR_ACCESS_DENIED) && hasMySession && hasProcSession && procSession == mySession {
				// Elevated TUN helpers launched via ShellExecuteEx("runas") are parented by
				// svchost.exe (AppInfo) and deny SYNCHRONIZE from a medium-IL updater, while
				// PROCESS_QUERY_LIMITED_INFORMATION alone often still exposes their image path.
				if qPath, qErr := queryProcessImagePath(n.PID); qErr == nil {
					if sameOrWithinDir(qPath, dir) {
						out = append(out, trackedProcess{pid: n.PID, elevated: true, name: filepath.Base(qPath)})
					}
				} else if errors.Is(qErr, windows.ERROR_ACCESS_DENIED) &&
					(strings.EqualFold(n.ExeName, "YouYu.exe") || strings.EqualFold(n.ExeName, "mihomo.exe")) {
					out = append(out, trackedProcess{pid: n.PID, elevated: true, name: n.ExeName})
				}
			}
			continue
		}
		if sameOrWithinDir(imgPath, dir) {
			out = append(out, trackedProcess{pid: n.PID, handle: h, name: filepath.Base(imgPath)})
			continue
		}
		_ = windows.CloseHandle(h)
	}
	return out
}

func queryProcessImagePath(pid uint32) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}

func waitDirectoryProcessesExit(dir string, selfPID uint32, deadline time.Time) {
	procs := findProcessesInDir(dir, selfPID)
	waitTrackedProcesses(procs, deadline)
}

const exitDeadlockConfirm = 600 * time.Millisecond

type exitDeadlockSample struct {
	at    time.Time
	birth int64
}

type exitDeadlockTracker struct {
	firstSeen map[uint32]exitDeadlockSample
}

func newExitDeadlockTracker() *exitDeadlockTracker {
	return &exitDeadlockTracker{firstSeen: make(map[uint32]exitDeadlockSample)}
}

func probeDeadlockedExitProcess(pid uint32, expectedExe string, threads uint32) (birth int64, exitCode uint32, stuck bool) {
	if pid == 0 || threads > 1 {
		return 0, 0, false
	}
	h, imgPath, err := processHandle(pid)
	if err != nil {
		return 0, 0, false
	}
	defer windows.CloseHandle(h)
	if expectedExe != "" && !samePath(imgPath, expectedExe) {
		return 0, 0, false
	}
	status, err := windows.WaitForSingleObject(h, 0)
	if err != nil || status != uint32(windows.WAIT_TIMEOUT) {
		return 0, 0, false
	}
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return 0, 0, false
	}
	if !isDeadlockedExitCandidate(true, code, threads) {
		return 0, 0, false
	}
	born, err := processBirth(h)
	if err != nil {
		return 0, 0, false
	}
	return born, code, true
}

func terminateConfirmedDeadlockedExit(pid uint32, expectedExe string, expectedBirth int64) bool {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return false
	}
	if expectedExe != "" && !samePath(windows.UTF16ToString(buf[:n]), expectedExe) {
		return false
	}
	born, err := processBirth(h)
	if err != nil || born != expectedBirth {
		return false
	}
	status, err := windows.WaitForSingleObject(h, 0)
	if err != nil || status != uint32(windows.WAIT_TIMEOUT) {
		return false
	}
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil || code == winStillActive {
		return false
	}
	if err := windows.TerminateProcess(h, code); err != nil {
		return false
	}
	_, _ = windows.WaitForSingleObject(h, 3000)
	return true
}

// observeAndReap checks candidate non-elevated PIDs and terminates only those
// confirmed stuck inside ExitProcess (exitCode != STILL_ACTIVE, Threads <= 1)
// for at least exitDeadlockConfirm.
func (t *exitDeadlockTracker) observeAndReap(expectedExe string, pids []uint32, now time.Time) (reaped, pending int) {
	if len(pids) == 0 {
		return 0, 0
	}
	nodes, err := snapshotProcessNodes()
	if err != nil {
		return 0, 0
	}
	threadsByPID := make(map[uint32]uint32, len(nodes))
	for _, n := range nodes {
		threadsByPID[n.PID] = n.Threads
	}
	for _, pid := range pids {
		threads, ok := threadsByPID[pid]
		if !ok {
			delete(t.firstSeen, pid)
			continue
		}
		birth, _, stuck := probeDeadlockedExitProcess(pid, expectedExe, threads)
		if !stuck {
			delete(t.firstSeen, pid)
			continue
		}
		prev, seen := t.firstSeen[pid]
		if !seen || prev.birth != birth {
			t.firstSeen[pid] = exitDeadlockSample{at: now, birth: birth}
			pending++
			continue
		}
		if now.Sub(prev.at) < exitDeadlockConfirm {
			pending++
			continue
		}
		if terminateConfirmedDeadlockedExit(pid, expectedExe, birth) {
			delete(t.firstSeen, pid)
			reaped++
		}
	}
	return reaped, pending
}

// reapWithConfirm returns immediately with 0 delay when no candidate is stuck in
// ExitProcess; otherwise waits up to exitDeadlockConfirm to confirm and reap.
func (t *exitDeadlockTracker) reapWithConfirm(expectedExe string, pids []uint32) int {
	total, pending := t.observeAndReap(expectedExe, pids, time.Now())
	if pending == 0 {
		return total
	}
	deadline := time.Now().Add(exitDeadlockConfirm + 250*time.Millisecond)
	for pending > 0 && time.Now().Before(deadline) {
		time.Sleep(150 * time.Millisecond)
		r, p := t.observeAndReap(expectedExe, pids, time.Now())
		total += r
		pending = p
	}
	return total
}

func waitParentExit(parent windows.Handle, parentPID uint32, expectedExe string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	tracker := newExitDeadlockTracker()
	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			return errors.New("原版本未退出")
		}
		slice := min(rem, 150*time.Millisecond)
		status, err := windows.WaitForSingleObject(parent, uint32(slice.Milliseconds()))
		if err != nil {
			return errors.New("原版本未退出")
		}
		if status == windows.WAIT_OBJECT_0 {
			return nil
		}
		if status != uint32(windows.WAIT_TIMEOUT) {
			return errors.New("原版本未退出")
		}
		var code uint32
		if windows.GetExitCodeProcess(parent, &code) == nil && code != winStillActive {
			_, _ = tracker.observeAndReap(expectedExe, []uint32{parentPID}, time.Now())
		}
	}
}
