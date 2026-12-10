//go:build !darwin

package main

import "github.com/egoist/mygo"

func configureMainChrome(_ *mygo.Window) {}
func setMainMinimumContentSize(w *mygo.Window, width, height int) {
	if w != nil && width > 0 && height > 0 {
		w.SetMinimumSize(width, height)
	}
}
func readMainMinSize(w *mygo.Window) (int, int) {
	if w == nil {
		return 0, 0
	}
	b := w.Bounds()
	return b.Width, b.Height
}
func setMainTrafficLightsAlpha(_ *mygo.Window, _ float64, _ bool) {}
func raiseNoticeAbovePet(_ *mygo.Window)                          {}
