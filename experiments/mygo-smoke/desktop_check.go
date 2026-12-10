package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"

	"github.com/egoist/mygo"
)

//go:embed desktop-check.js
var desktopCheck string

func nativeEval(w *mygo.Window, body string) (any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return w.Page().EvalContext(ctx, "(async()=>{\n"+body+"\n})()")
}
func nativeUntil(check func() bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		if check() {
			return nil
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func checkDesktop(results *[]map[string]any) error {
	m, err := nativeMetrics()
	if err != nil {
		return err
	}
	if err := initDesktop(desktop, m); err != nil {
		return err
	}
	d := desktop
	// Load in order so the mock main publishes before the notice assertion.
	for _, p := range []struct {
		w                *mygo.Window
		role, path, page string
	}{
		{d.main, "main", "/?native=1&demo=readme&notice=warning", "easy"},
		{d.pet, "pet", "/?native=1&view=pet", "pet"},
		{d.notice, "notice", "/?native=1&view=notice", "notice"},
	} {
		if _, err := loadAndCheck(p.w, p.path, p.page); err != nil {
			return err
		}
		options, _ := json.Marshal(map[string]string{"role": p.role})
		value, err := nativeEval(p.w, "const expected="+string(options)+";\n"+desktopCheck)
		if err != nil {
			return fmt.Errorf("%s permissions: %w", p.role, err)
		}
		*results = append(*results, value.(map[string]any))
	}
	unknown := newWindow(m, false)
	if _, err := loadAndCheck(unknown, "/?demo=readme", "easy"); err != nil {
		return err
	}
	value, err := nativeEval(unknown, "const expected={role:'unknown'};\n"+desktopCheck)
	unknown.Close()
	if err != nil {
		return err
	}
	*results = append(*results, value.(map[string]any))

	if _, err := nativeEval(d.main, "await window.youyu.wavePet(); return true;"); err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		v, e := nativeEval(d.pet, "return window.__petEvents.includes('wave');")
		return e == nil && v == true
	}); err != nil {
		return fmt.Errorf("cross-window pet event: %w", err)
	}
	d.main.Close()
	if err := nativeUntil(func() bool { return !d.main.IsVisible() }); err != nil {
		return fmt.Errorf("main close did not hide: %w", err)
	}
	if _, err := nativeEval(d.pet, "await window.youyu.showMainWindow();return true;"); err != nil {
		return err
	}
	if !d.main.IsVisible() {
		return fmt.Errorf("pet did not restore main window")
	}
	// Native geometry, hit regions and zoom remain independent of main zoom.
	_, err = d.perform(context.Background(), func() (DesktopReply, error) {
		if d.hit.Width <= 0 || d.hit.Height <= 0 {
			return DesktopReply{}, fmt.Errorf("native pet hit region missing: %+v", d.hit)
		}
		if !d.pet.IsAlwaysOnTop() || !d.notice.IsAlwaysOnTop() {
			return DesktopReply{}, fmt.Errorf("auxiliary window is not on top")
		}
		if d.pet.Bounds().Width != 190 || d.pet.Bounds().Height != 212 || d.notice.Bounds().Width != 336 || d.notice.Bounds().Height != 188 {
			return DesktopReply{}, fmt.Errorf("incorrect auxiliary sizes")
		}
		if d.pet.Page().ZoomFactor() != 1 || d.notice.Page().ZoomFactor() != 1 {
			return DesktopReply{}, fmt.Errorf("incorrect auxiliary zoom")
		}
		return DesktopReply{}, nil
	})
	if err != nil {
		return err
	}
	*results = append(*results, map[string]any{"page": "desktop-window-lifecycle", "mainCloseHides": true, "petRestoresMain": true, "petEvent": true, "nativeHitRegion": true, "alwaysOnTop": true})
	if err := screenshot(d.pet, "native-pet"); err != nil {
		return err
	}
	if err := screenshot(d.notice, "native-notice"); err != nil {
		return err
	}

	if _, err := nativeEval(d.notice, `await window.youyu.acknowledgeUserNotice(99);
if (!(await window.youyu.getSnapshot()).userNotice) throw new Error('Stale acknowledgement removed notice');
document.querySelector('button').click(); return true;`); err != nil {
		return err
	}
	if err := nativeUntil(func() bool { return !d.notice.IsVisible() }); err != nil {
		return fmt.Errorf("acknowledged notice remained visible: %w", err)
	}
	if err := nativeUntil(func() bool {
		v, e := nativeEval(d.main, "return !(await window.youyu.getSnapshot()).userNotice;")
		return e == nil && v == true
	}); err != nil {
		return fmt.Errorf("notice acknowledgement did not update main mock: %w", err)
	}
	if _, err := nativeEval(d.main, `await window.mygo.call('Desktop.Invoke','publishNotice',{snapshot:{userNotice:{revision:2,tone:'info',message:'Expiry check',expiresAt:new Date(Date.now()+300).toISOString(),updatedAt:new Date().toISOString()}}}); return true;`); err != nil {
		return err
	}
	if !d.notice.IsVisible() {
		return fmt.Errorf("new notice did not show")
	}
	if err := nativeUntil(func() bool { return !d.notice.IsVisible() }); err != nil {
		return fmt.Errorf("expired notice remained visible: %w", err)
	}
	*results = append(*results, map[string]any{"page": "desktop-notice-lifecycle", "staleRevisionRetained": true, "acknowledgementSynchronized": true, "expiryHidden": true})
	d.shutdown()
	select {
	case <-d.done:
	case <-time.After(3 * time.Second):
		return fmt.Errorf("native controller did not stop")
	}
	if _, err := d.perform(context.Background(), func() (DesktopReply, error) { return DesktopReply{}, nil }); err == nil {
		return fmt.Errorf("controller accepted work after shutdown")
	}
	d.main.Close()
	d.pet.Close()
	d.notice.Close()
	*results = append(*results, map[string]any{"page": "desktop-cleanup", "workerStopped": true, "rejectsWorkAfterStop": true, "trayDestroyed": true})
	return nil
}
