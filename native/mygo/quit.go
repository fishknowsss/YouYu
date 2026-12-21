package main

import (
	"github.com/egoist/mygo"
	"log"
	"sync/atomic"
)

type Core struct {
	relaunch     atomic.Bool
	quitPending  atomic.Bool
	quitReady    atomic.Bool
	repairDialog atomic.Bool
}

var core = &Core{}

func (c *Core) beforeQuit(e *mygo.QuitEvent) bool {
	if c.quitReady.Load() {
		return true
	}
	e.PreventDefault()
	if c.quitPending.Swap(true) {
		return false
	}
	go func() {
		if err := closeForExit(); err != nil {
			c.relaunch.Store(false)
			log.Printf("exit cleanup: %v", err)
			desktop.action(desktop.showMain)
			c.quitPending.Store(false)
			return
		}
		closeTunnel()
		c.quitReady.Store(true)
		if c.relaunch.Load() {
			mygo.App.Relaunch()
		} else {
			mygo.App.Quit()
		}
	}()
	return false
}
