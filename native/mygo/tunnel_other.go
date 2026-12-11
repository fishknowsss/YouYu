//go:build !darwin

package main

import "errors"

func tunnelCall(op string, port int) error { return errors.New("macOS only") }

func tunnelRegistration() int { return -1 }
