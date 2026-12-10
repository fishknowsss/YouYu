//go:build !darwin

package main

import "github.com/egoist/mygo"

func configureMainChrome(_ *mygo.Window)                  {}
func setMainMinimumContentSize(w *mygo.Window, width, height int) {
	if w != nil && width > 0 && height > 0 {
		w.SetMinimumSize(width, height)
	}
}
func raiseNoticeAbovePet(_ *mygo.Window) {}
