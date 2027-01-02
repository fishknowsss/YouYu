// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type nativeCaller struct{}
type home struct {
	marks                          marks
	win                            atomic.Pointer[mygo.Window]
	painted                        atomic.Bool
	ctx                            context.Context
	cancel                         context.CancelFunc
	initial                        *biz.AppSnapshot
	data                           *ui.Signal[*biz.AppSnapshot]
	rates                          *ui.Signal[[]biz.RateSample]
	draft, filter, notice, busy    *ui.Signal[string]
	press, colorMix, picker        *ui.Animated
	message                        *ui.Signal[easyMessage]
	messageRequest                 uint64
	portSeen                       *ui.Signal[int64]
	hovered                        *ui.Signal[bool]
	pro, all, visible, connected   *ui.Signal[bool]
	page                           *ui.Signal[int]
	fromPage, toPage, unlockClicks int
	moving                         *ui.Signal[float32]
	begin                          time.Time
	aim, entering, returning       bool
	gatherStarted                  bool
	spring                         func(bool, bool)
	loop                           *ui.FrameLoop
	glyphCursor, prepareCursor     int
	instantFrom                    ui.Size
	resizeEpoch                    atomic.Uint64
	resizeTimer                    *time.Timer
	dialogs                        [4]*ui.Signal[*nativeDialog]
	dismissNotice                  func()
	dispatch                       func(string, []any, func(any, error))
	serial, applied                uint64
	refreshing, again              bool
	operationID                    string
	prefs                          nativePreferences
	netUI                          *nativeNetworkState
	nodes                          nativeNodes
}

var homes sync.Map

// Keep the DOM-driven verification fixture and an explicit WebView fallback.
func nativeMainEnabled() bool { return !verifyWindow && os.Getenv("YOUYU_NATIVE_UI") != "0" }

func newNativeHome(d *biz.AppSnapshot, pro bool) *home {
	registerMainFonts()
	ctx, cancel := context.WithCancel(context.Background())
	return &home{initial: d, aim: pro, ctx: ctx, cancel: cancel}
}
func windowHome(w *mygo.Window) *home {
	if v, ok := homes.Load(w); ok {
		return v.(*home)
	}
	return nil
}
func (h *home) attach(w *mygo.Window) {
	h.win.Store(w)
	homes.Store(w, h)
	w.OnClosed(func() { h.win.Store(nil); homes.Delete(w); h.cancel() })
	w.OnReadyToShow(func() {
		h.painted.Store(true)
		desktop.action(func() {
			if desktop.isMainWindow(w) {
				desktop.rendererReady(true)
			}
		})
	})
	hide := func() { h.post(func() { h.visible.Set(false) }) }
	show := func() {
		h.post(func() {
			if !h.visible.Peek() {
				h.visible.Set(true)
				h.refresh(0)
			}
		})
	}
	w.OnShow(show)
	w.OnRestore(show)
	w.OnMinimize(hide)
	w.OnHide(hide)
}
func (h *home) post(fn func()) {
	if w := h.win.Load(); w != nil {
		w.Update(func() {
			if h.win.Load() == w && desktop.isMainWindow(w) && h.data != nil {
				fn()
			}
		})
	}
}
func notifyMainSnapshot(w *mygo.Window, revision uint64) {
	if h := windowHome(w); h != nil {
		h.post(func() { h.refresh(revision) })
		return
	}
	_ = SnapshotChanged.Emit(w, revision)
}
func (h *home) refresh(revision uint64) {
	if revision > 0 && h.data.Peek().ChangeRevision >= revision {
		return
	}
	if h.refreshing {
		h.again = true
		return
	}
	h.refreshing = true
	h.request("getSnapshot", func(_ any, err error) {
		h.refreshing = false
		if err != nil {
			h.notify(err.Error())
		}
		if h.again {
			h.again = false
			h.refresh(0)
		}
	})
}
func (h *home) setUpdate(v desktopUpdateState) {
	d := *h.data.Peek()
	if v.Revision >= d.Update.Revision {
		d.Update = v
		h.data.Set(&d)
	}
}
func (h *home) setUsage(v usagePatch) {
	d := *h.data.Peek()
	if d.ActiveSubscriptionID != v.ActiveSubscriptionID || v.Runtime.SampledAt < d.Runtime.SampledAt {
		return
	}
	d.Runtime, d.Traffic, d.SubscriptionTraffic = v.Runtime, v.Traffic, v.SubscriptionTraffic
	h.data.Set(&d)
}
func (h *home) request(method string, done func(any, error), args ...any) {
	h.serial++
	seq := h.serial
	if h.message != nil && !h.pro.Peek() && easyAction(method) {
		h.messageRequest = seq
		h.message.Set(easyMessage{})
	}
	if args == nil {
		args = []any{}
	}
	finish := func(v any, err error) {
		if next, ok := v.(biz.AppSnapshot); ok && err == nil {
			old := h.data.Peek()
			if next.ChangeRevision > old.ChangeRevision || next.ChangeRevision == old.ChangeRevision && seq >= h.applied {
				if next.Update.Revision < old.Update.Revision {
					next.Update = old.Update
				}
				if next.Status == old.Status && next.ActiveSubscriptionID == old.ActiveSubscriptionID && old.Runtime.SampledAt > next.Runtime.SampledAt && next.RouteEpoch == old.RouteEpoch {
					next.Runtime, next.Traffic, next.SubscriptionTraffic = old.Runtime, old.Traffic, old.SubscriptionTraffic
				}
				if old.RouteEpoch != next.RouteEpoch || old.Status != next.Status {
					h.rates.Set(nil)
				}
				h.applied = seq
				h.data.Set(&next)
				v = next
			} else {
				v = *old
			}
		}
		if done != nil {
			done(v, err)
		} else if err != nil {
			h.notify(err.Error())
		}
		if h.messageRequest == seq {
			h.actionMessage(method, v, err)
		}
	}
	if h.dispatch != nil {
		h.dispatch(method, args, finish)
		return
	}
	w := h.win.Load()
	if w == nil || w.Page() != nil || windowHome(w) != h || !desktop.isMainWindow(w) {
		finish(nil, errors.New("主窗口不可用"))
		return
	}
	go func() {
		blob, err := json.Marshal(args)
		var result any
		if err == nil && h.win.Load() == w && desktop.isMainWindow(w) {
			ctx := context.WithValue(h.ctx, nativeCaller{}, h)
			result, err = service.invokeWindow(ctx, w, method, blob, 0)
		}
		h.post(func() { finish(result, err) })
	}()
}
func (h *home) call(method string, args ...any) { h.request(method, nil, args...) }
func (h *home) operation(method string, done func(any, error), args ...any) {
	if h.busy.Peek() != "" {
		err := errors.New("请等待当前操作完成")
		if done != nil {
			done(nil, err)
		} else {
			h.notify(err.Error())
		}
		return
	}
	id := rand.Text()
	h.busy.Set(method)
	h.operationID = id
	op := biz.OperationRequest{RequestID: id}
	switch method {
	case "testAllNodes", "updateSubscription":
		args = append([]any{op}, args...)
	default:
		args = append(args, op)
	}
	h.request(method, func(v any, err error) {
		if id != h.operationID {
			return
		}
		h.busy.Set("")
		h.operationID = ""
		if done != nil {
			done(v, err)
		} else if err != nil {
			h.notify(err.Error())
		}
		if err != nil && h.win.Load() != nil {
			h.refresh(0)
		}
	}, args...)
}
func (h *home) cancelOperation() {
	if h.operationID != "" {
		h.call("cancelOperation", h.operationID)
	}
}
func (h *home) every(interval time.Duration, fn func()) {
	c := ui.Current()
	ui.Effect(func() {
		if !h.visible.Get() {
			return
		}
		var cancel func()
		var tick func()
		tick = func() { cancel = c.After(interval, tick); fn() }
		cancel = c.After(interval, tick)
		ui.OnCleanup(func() { cancel() })
	})
}

// The window spring and the ink share one timeline. A slow initial layout
// must not move the spring's start to the next completed paint.
func (h *home) scheduleResize(pro, animated bool, delay time.Duration) {
	w := h.win.Load()
	if w == nil {
		return
	}
	epoch := h.resizeEpoch.Add(1)
	if h.resizeTimer != nil {
		h.resizeTimer.Stop()
	}
	mode := "easy"
	if pro {
		mode = "advanced"
	}
	start := func() {
		desktop.action(func() {
			if desktop.main != w || h.win.Load() != w || epoch != h.resizeEpoch.Load() {
				return
			}
			if desktop.mode != mode {
				desktop.beginMainResize(w, mode, animated)
			}
			if !animated {
				// Snap, a constrained screen or a canceled resize can keep the
				// same bounds. No size notification will arrive in that case.
				h.post(func() {
					if h.instantFrom.Width > 0 {
						b := mainContentBounds(w)
						c := ui.Current()
						size, z := c.Size().Get(), c.Zoom()
						h.confirmInstant(epoch, b.Width, b.Height, size.Width*z, size.Height*z)
					}
				})
			}
		})
	}
	if delay <= 0 {
		start()
		return
	}
	h.resizeTimer = time.AfterFunc(delay, start)
}
func (h *home) openPro(i int) {
	if !h.aim {
		h.toggle()
	}
	if h.instantFrom.Width > 0 {
		h.toPage = i
	} else if h.pro.Peek() {
		h.page.Set(i)
	} else if h.returning {
		h.fromPage = i
	} else {
		h.toPage = i
	}
}
func (h *home) openPage(i int) {
	if !h.pro.Peek() && (i == 1 || i == 6) {
		if h.data.Peek().Status == "failed" {
			return
		}
		h.message.Set(easyMessage{})
	}
	if i >= 2 && i <= 5 {
		h.openPro(i)
		return
	}
	h.page.Set(i)
}
func (h *home) shortcut(key string) {
	if h.dialogs[0].Peek() != nil {
		return
	}
	switch key {
	case "settings":
		h.openPro(6)
	case "hide":
		if w := h.win.Load(); w != nil {
			desktop.action(func() {
				if desktop.main == w {
					desktop.closeOrHideMainLocked()
				}
			})
		}
	case "refresh":
		if h.busy.Peek() == "" && hasNativeSource(h.data.Peek()) && !ui.Current().FocusTakesText() {
			h.updateSubscription()
		}
	default:
		if ui.Current().FocusTakesText() {
			return
		}
		for i, n := range []int{0, 1, 4, 2, 5, 6, 3} {
			if key == "page:"+strconv.Itoa(i+1) {
				h.openPro(n)
				return
			}
		}
	}
}
func emitMainShortcut(w *mygo.Window, key string) error {
	if h := windowHome(w); h != nil {
		h.post(func() { h.shortcut(key) })
		return nil
	}
	if key == "settings" {
		return settingsRequested.Emit(w, true)
	}
	return ShortcutTriggered.Emit(w, key)
}
