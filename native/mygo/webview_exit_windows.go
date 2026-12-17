package main

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func init() {
	// MyGo runs OnQuit handlers in registration order. Finish the profile
	// handoff before RequestSingleInstanceLock's handler releases the socket
	// and before a relaunch or installer can start the next process.
	mygo.App.OnQuit(func() {
		start := time.Now()
		if closed := desktop.mainCloseAt.Load(); closed != nil {
			start = *closed
		}
		if err := waitForWebViewExit(start.Add(5 * time.Second)); err != nil {
			log.Printf("WebView2 shutdown: %v", err)
			if verifyWindow {
				failed.Store(true)
			}
		}
	})
}

// MyGo closes the controller on window destruction, but the separate
// browser can still be writing the profile. Take one snapshot at final
// exit only. Never open a process with termination or write permissions.
func waitForWebViewExit(deadline time.Time) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	pid := windows.GetCurrentProcessId()
	var item windows.ProcessEntry32
	item.Size = uint32(unsafe.Sizeof(item))
	for err = windows.Process32First(snap, &item); err == nil; err = windows.Process32Next(snap, &item) {
		if item.ParentProcessID != pid || !strings.EqualFold(windows.UTF16ToString(item.ExeFile[:]), "msedgewebview2.exe") {
			continue
		}
		if e := waitForBrowserChild(item.ProcessID, pid, deadline); e != nil {
			return e
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil
	}
	return err
}

func waitForBrowserChild(pid, parent uint32, deadline time.Time) error {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil // already exited
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	// Either PID may have been reused. Check the pinned process, not just
	// the executable name and parent recorded in the snapshot.
	var info windows.PROCESS_BASIC_INFORMATION
	if err := windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return err
	}
	if info.InheritedFromUniqueProcessId != uintptr(parent) {
		return nil
	}
	var path [32768]uint16
	n := uint32(len(path))
	if err := windows.QueryFullProcessImageName(h, 0, &path[0], &n); err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Base(windows.UTF16ToString(path[:n])), "msedgewebview2.exe") {
		return nil
	}
	var created, hostCreated, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exit, &kernel, &user); err != nil {
		return err
	}
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &hostCreated, &exit, &kernel, &user); err != nil {
		return err
	}
	if created.Nanoseconds() < hostCreated.Nanoseconds() {
		return nil
	}
	status, err := windows.WaitForSingleObject(h, uint32(max(0, time.Until(deadline).Milliseconds())))
	if err != nil {
		return err
	}
	if status != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("browser still active at shutdown deadline (status=%d)", status)
	}
	return nil
}
