// SPDX-License-Identifier: GPL-3.0-only
//go:build darwin && !ios

package mygo

// ReadDesktopLoginItem is only called after App.WhenReady. The Darwin
// reader uses a thread-local autorelease pool and ServiceManagement or
// the legacy launch-agent file. Registration still goes through AppKit.
func (a *Application) ReadDesktopLoginItem() bool {
	return backend().App().OpenAtLogin(appID(), packageSlug, a.Name(), loginArg)
}
