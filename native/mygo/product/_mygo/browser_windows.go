package windows

import "unsafe"

// WebView2.h, SDK 1.0.4191.47, ICoreWebView2Environment5.
// Subscribe to the existing environment without starting a browser for a tray-only launch.
func (b *Backend) WatchBrowserExit(notify func(uint32)) func() {
	var env uintptr
	var token int64
	stopped := false
	b.whenEnvironment(func() {
		if stopped {
			return
		}
		iid := guid("319e423d-e0d7-4b8d-9254-ae9475de9b17")
		v5 := queryInterface(b.env, &iid)
		if v5 == 0 {
			return
		}
		hr := withHandler(func(_, args uintptr) {
			var pid uint32
			if !stopped && args != 0 && !failed(comCall(args, 4, uintptr(unsafe.Pointer(&pid)))) && pid != 0 {
				notify(pid)
			}
		}, func(handler uintptr) uintptr {
			return comCall(v5, 12, handler, uintptr(unsafe.Pointer(&token)))
		})
		if failed(hr) {
			release(v5)
			return
		}
		env = v5
	})
	return func() {
		stopped = true
		if env != 0 {
			comCall(env, 13, uintptr(token))
			release(env)
			env = 0
		}
	}
}

// Explorer may have been replaced since the last TaskbarButtonCreated.
// Drop both the old COM object and a failed initialization on the UI thread.
func (b *Backend) ResetTaskbarConnection() {
	old := b.taskbarList
	b.taskbarList, b.taskbarFailed = 0, false
	release(old)
}
