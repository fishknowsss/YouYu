package main

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// MyGo callbacks cannot wait for disk or controller I/O. Preserve their order
// even if a resume arrives before the suspend worker gets the lifecycle lock.
// The worker exits when the burst ends. There is no background polling.
type powerEvents struct {
	mu      sync.Mutex
	pending []string
	handle  func(string)
}

func (q *powerEvents) push(event string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(q.pending)
	if n > 0 && q.pending[n-1] == event {
		return
	}
	q.pending = append(q.pending, event)
	if n == 0 {
		go q.drain(event)
	}
}

func (q *powerEvents) drain(event string) {
	for {
		q.handle(event)
		q.mu.Lock()
		if len(q.pending) == 1 {
			q.pending = nil
			q.mu.Unlock()
			return
		}
		q.pending = q.pending[1:]
		event = q.pending[0]
		q.mu.Unlock()
	}
}

func (d *Desktop) watchPower() {
	q := &powerEvents{handle: d.onPowerEvent}
	mygo.Power.OnSuspend(func() { q.push("prepareSleep") })
	mygo.Power.OnResume(func() { q.push("resumeNetwork") })
	mygo.Power.OnLockScreen(func() { q.push("lock") })
	mygo.Power.OnUnlockScreen(func() { q.push("unlock") })
}

func (d *Desktop) onPowerEvent(event string) {
	if d.stopping.Load() || service.closing.Load() {
		return
	}
	ctx := context.Background()
	switch event {
	case "lock", "unlock":
		_, _ = d.perform(ctx, func() (DesktopReply, error) {
			d.setScreenLocked(event == "lock")
			return DesktopReply{}, nil
		})
	case "prepareSleep", "resumeNetwork":
		if event == "prepareSleep" {
			updateChecks.sleep(true)
		}
		_, _ = service.call(ctx, event)
		if event == "resumeNetwork" {
			updateChecks.sleep(false)
		}
	}
}

func (d *Desktop) setScreenLocked(locked bool) {
	if locked == d.screenLocked {
		return
	}
	d.screenLocked = locked
	if locked {
		d.cancelPetDrag()
		d.resetDock()
		if w := d.pet; w != nil {
			if len(d.steps) > 0 || d.state == "fallRecover" {
				d.state = petHome(w.bounds, d.petDisplay.WorkArea)
			}
			d.steps = nil
			w.focus = false
			w.nextFrame, w.nextAmbient = time.Time{}, time.Time{}
			w.Hide()
		}
		return
	}
	if w := d.pet; w != nil && d.petVisible && d.petReady {
		d.refreshPetDisplay()
		now := time.Now()
		d.fullscreen.next = time.Time{}
		d.updateFullscreen(now)
		if !d.fullscreen.suppressed {
			d.playPet(d.state, now)
			if d.drawPet(now) && !verifyWindow {
				w.ShowInactive()
			}
		}
	}
	if d.main != nil && d.mainReady && d.main.IsVisible() && !d.main.IsMinimized() {
		_ = SnapshotChanged.Emit(d.main, 0)
	}
}
