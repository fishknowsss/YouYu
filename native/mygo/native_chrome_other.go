//go:build !darwin

package main

import "github.com/egoist/mygo"

func configureMainChrome(_ *mygo.Window) {}
func setMainMinimumContentSize(w *mygo.Window, width, height int) {
	if w != nil && width > 0 && height > 0 {
		// MyGo passes this size directly to Win32's minimum tracking frame.
		// Include the invisible resize borders around the WebView client.
		frame, content := w.Bounds(), w.ContentBounds()
		w.SetMinimumSize(width+max(0, frame.Width-content.Width), height+max(0, frame.Height-content.Height))
	}
}
func setMainTrafficLightsAlpha(_ *mygo.Window, _ float64, _ bool) {}
func raiseNoticeAbovePet(_ *mygo.Window)                          {}
