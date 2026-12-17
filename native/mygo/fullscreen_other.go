//go:build !windows

package main

func fullscreenOnPetDisplay(uintptr) bool { return false }
