package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

const updateDay = 24 * time.Hour

var updateChecks = newUpdateSchedule()

type checkSchedule struct {
	mu                                       sync.Mutex
	changed                                  chan struct{}
	due, readyAt, nextRecovery               time.Time
	attempt                                  int
	waitProxy, sleeping, expedited, reserved bool
}

func newUpdateSchedule() *checkSchedule {
	return &checkSchedule{changed: make(chan struct{}, 1)}
}

func (p *checkSchedule) signal() {
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

// Deadlines use wall time: sleep may pause an OS monotonic clock.
func (p *checkSchedule) complete(started time.Time, err error) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now().Round(0)
	p.reserved = false
	p.waitProxy = errors.Is(err, errWaitingForProxy)
	var temporary interface{ Temporary() bool }
	delay := updateDay
	switch {
	case p.waitProxy:
		delay = 15 * time.Minute
		p.attempt = 0
	case err == nil || errors.As(err, &temporary) && !temporary.Temporary():
		p.attempt = 0
		p.nextRecovery = time.Time{}
	default:
		steps := [...]time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour}
		delay = steps[min(p.attempt, len(steps)-1)]
		p.attempt++
	}
	p.due = now.Add(delay)
	p.expedited = false
	if p.readyAt.After(started.Round(0)) {
		p.advanceLocked(now)
	}
	p.signal()
	return p.due.Sub(now)
}

func (p *checkSchedule) networkReady() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.readyAt = time.Now().Round(0)
	p.advanceLocked(p.readyAt)
}

func (p *checkSchedule) advanceLocked(now time.Time) {
	if p.sleeping || p.attempt == 0 && !p.waitProxy {
		return
	}
	next := now.Add(2 * time.Second)
	if next.Before(p.nextRecovery) {
		next = p.nextRecovery
	}
	if next.Before(p.due) {
		p.due = next
		p.expedited = true
		p.signal()
	}
}

func (p *checkSchedule) sleep(sleeping bool) {
	p.mu.Lock()
	p.sleeping = sleeping
	if sleeping && p.reserved {
		p.due = time.Now().Round(0) // retry a canceled in-flight check after resume
	}
	p.signal()
	p.mu.Unlock()
	if sleeping {
		updates.mu.Lock()
		if updates.background != nil {
			updates.background()
		}
		updates.mu.Unlock()
	} else {
		p.networkReady()
	}
}

func (p *checkSchedule) next() (time.Duration, bool, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now().Round(0)
	if p.due.IsZero() {
		p.due = now.Add(30 * time.Second)
	}
	return p.due.Sub(now), p.attempt > 0 && !p.sleeping, p.sleeping
}

func (p *checkSchedule) claim() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now().Round(0)
	if p.sleeping || now.Before(p.due) {
		return false
	}
	// Consume the cooldown on dispatch, not while an earlier failed check is still completing.
	if p.expedited {
		p.nextRecovery = now.Add(30 * time.Second)
		p.expedited = false
	}
	// A busy installer, canceled check or rejected quit must not consume a day.
	p.due = now.Add(time.Minute)
	p.reserved = true
	return true
}

func startUpdateScheduler() {
	if updatePublicKey == "" {
		return
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return
	}
	updateSchedule.Do(func() {
		go updateChecks.run(desktop.stop, engine.WatchUpdateRecovery, func() {
			_ = checkOrInstall(context.Background(), false, true)
		})
	})
}

func (p *checkSchedule) run(stop <-chan struct{}, watchNetwork func(bool), check func()) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	defer watchNetwork(false)
	for {
		delay, watch, sleeping := p.next()
		watchNetwork(watch)
		var tick <-chan time.Time
		if !sleeping {
			timer.Reset(delay)
			tick = timer.C
		} else {
			timer.Stop()
		}
		select {
		case <-stop:
			return
		case <-p.changed:
		case <-tick:
			if p.claim() {
				check()
				p.mu.Lock()
				p.reserved = false
				p.mu.Unlock()
			}
		}
	}
}

func (p *checkSchedule) proxyReleased() {
	p.mu.Lock()
	waiting := p.waitProxy
	p.mu.Unlock()
	if waiting {
		p.networkReady()
	}
}
