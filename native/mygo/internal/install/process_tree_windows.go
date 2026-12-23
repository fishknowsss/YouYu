//go:build windows

package install

import (
	"errors"
	"path/filepath"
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
		if hasMySession {
			var s uint32
			if windows.ProcessIdToSessionId(n.PID, &s) == nil && s != mySession {
				continue
			}
		}
		h, imgPath, openErr := processHandle(n.PID)
		if openErr != nil {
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

func waitDirectoryProcessesExit(dir string, selfPID uint32, deadline time.Time) {
	procs := findProcessesInDir(dir, selfPID)
	waitTrackedProcesses(procs, deadline)
}
