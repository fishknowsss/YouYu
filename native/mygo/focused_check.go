package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"time"
)

// A small incremental check; the 28 previously accepted checks stay opt-in.
func checkFocused() error {
	m, err := nativeMetrics()
	if err != nil {
		return err
	}
	if err := initDesktop(desktop, m); err != nil {
		return err
	}
	d := desktop
	d.main.SetVisibleOnAllWorkspaces(true)
	d.main.SetAlwaysOnTop(true)
	if _, err := loadAndCheck(d.main, "/?native=1&demo=readme&notice=warning", "easy"); err != nil {
		return err
	}
	initial := d.main.ContentBounds()
	if initial.Width != 380 || initial.Height != 420 {
		return fmt.Errorf("compact window is %+v", initial)
	}
	if minW, minH := readMainMinSize(d.main); minW != initial.Width || minH != initial.Height {
		return fmt.Errorf("compact minSize (%dx%d) != content (%dx%d), frame=%+v", minW, minH, initial.Width, initial.Height, d.main.Bounds())
	}
	value, err := nativeEval(d.main, `
const region=element=>getComputedStyle(element).getPropertyValue('--app-region').trim();
if(region(document.elementFromPoint(innerWidth/2,8))!=='drag') throw new Error('Top strip is not draggable');
if(region(document.querySelector('.main-surface'))!=='no-drag') throw new Error('Main content steals window drags');
if(region(document.querySelector('button'))!=='no-drag') throw new Error('Button is draggable');
const mark=document.querySelector('.easy-power-button .brand-mark-lg');
const launch=document.querySelector('.easy-shell .launch-panel');
const power=mark.closest('button');
const feedback=document.querySelector('.easy-connection-feedback');
if (power.querySelector('.mac-material') || getComputedStyle(power).backgroundColor!=='rgba(0, 0, 0, 0)') throw new Error('Compact connection button has a decorative background');
if (document.querySelector('.mac-titlebar-brand') || getComputedStyle(feedback).backgroundColor!=='rgba(0, 0, 0, 0)') throw new Error('Compact chrome has an extra title or status badge');
if (getComputedStyle(feedback.querySelector('.easy-connection-announcement')).width!=='1px') throw new Error('Compact connection feedback should keep its original icon');
if(getComputedStyle(mark).filter!=='none') throw new Error('Mac compact icon still has a CSS filter halo');
if(getComputedStyle(launch).overflow!=='visible') throw new Error('Mac compact icon container clips its edges');
const hit=power.getBoundingClientRect(), artwork=mark.getBoundingClientRect();
const hitAt=(x,y)=>document.elementFromPoint(x,y)?.closest('.easy-power-button')===power;
if(hit.width!==124 || hit.height!==138 || !hitAt(hit.x+hit.width/2,hit.y+hit.height/2) ||
  hitAt(artwork.left-5,hit.y+hit.height/2) || hitAt(hit.right+4,hit.y+hit.height/2) ||
  hitAt(hit.x+hit.width/2,hit.bottom+4)) throw new Error('Compact button reacts outside the artwork');
return {top:'drag',content:'no-drag',button:'no-drag',iconFilter:'none',iconOverflow:'visible'};`)
	if err != nil {
		return err
	}
	if err := screenshot(d.main, "mac-easy"); err != nil {
		return err
	}
	_, err = nativeEval(d.main, `document.querySelector('.mac-mode-button').click();return true;`)
	if err != nil {
		return err
	}
	var expandFrames []map[string]any
	if value, sampleErr := nativeEval(d.main, macChromeFrameProbe+`
const frames=[];
const started=performance.now();
while(performance.now()-started<1200){
  await new Promise(resolve=>setTimeout(resolve,16));
  const power=document.querySelector('.easy-power-button')?.getBoundingClientRect();
  const powerElement=document.querySelector('.easy-power-button');
  const powerStyle=powerElement?getComputedStyle(powerElement):null;
  const mark=document.querySelector('.easy-power-button .brand-mark-lg');
  const markRect=mark?.getBoundingClientRect();
  const markStyle=mark?getComputedStyle(mark):null;
  frames.push({w:innerWidth,h:innerHeight,mode:document.documentElement.dataset.youyuMode||'',transition:document.documentElement.dataset.youyuTransition||'',advanced:!!document.querySelector('.advanced-shell'),power:power?{x:power.x,y:power.y,width:power.width,height:power.height}:null,mark:markRect?{x:markRect.x,y:markRect.y,width:markRect.width,height:markRect.height,transform:markStyle?.transform||'none'}:null,iconOpacity:Number(powerStyle?.opacity||1),opacity:Number(getComputedStyle(document.querySelector('.main-surface')).opacity),chrome:readChrome(),workspace:readWorkspace()});
}
return frames;`); sampleErr == nil {
		if encoded, ok := json.Marshal(value); ok == nil {
			_ = json.Unmarshal(encoded, &expandFrames)
		}
	} else {
		return fmt.Errorf("expand frame sampling failed: %w", sampleErr)
	}
	var firstProfessionalFrame any
	for _, frame := range expandFrames {
		if frame["advanced"] == true {
			if frame["opacity"] != float64(1) || frame["workspace"] == nil {
				return fmt.Errorf("professional surface faded or disappeared at handoff: %+v", frame)
			}
			if firstProfessionalFrame == nil {
				firstProfessionalFrame = frame["workspace"]
			}
			if !reflect.DeepEqual(firstProfessionalFrame, frame["workspace"]) {
				return fmt.Errorf("professional layout moved after its first visible frame: %v → %v", firstProfessionalFrame, frame["workspace"])
			}
			if width, ok := frame["w"].(float64); ok && width < 700 {
				return fmt.Errorf("professional layout appeared during compact viewport expansion: %+v", frame)
			}
		}
		if mark, ok := frame["mark"].(map[string]any); ok {
			if transform, ok := mark["transform"].(string); ok && transform != "none" {
				return fmt.Errorf("compact icon transform changed during expansion: %+v", frame)
			}
			if width, ok := mark["width"].(float64); ok && (math.Abs(width-146) > 0.5) {
				return fmt.Errorf("compact icon width changed during expansion: %+v", frame)
			}
		}
	}
	if firstProfessionalFrame == nil {
		return fmt.Errorf("professional handoff was not captured")
	}
	fadeBeforeResize := false
	for _, frame := range expandFrames {
		if width, wok := frame["w"].(float64); wok && width <= 380.5 {
			if opacity, ook := frame["iconOpacity"].(float64); ook && opacity < 0.15 {
				fadeBeforeResize = true
			}
		}
	}
	if !fadeBeforeResize {
		return fmt.Errorf("compact icon did not finish fading before expansion resize: %+v", expandFrames[:min(len(expandFrames), 12)])
	}
	if value, sampleErr := nativeEval(d.main, `
const button=document.querySelector('.easy-power-button');
const mark=document.querySelector('.easy-power-button .brand-mark-lg');
const buttonStyle=button?getComputedStyle(button):null;
const markStyle=mark?getComputedStyle(mark):null;
return {button:buttonStyle?.opacity ?? 'none',mark:markStyle?.opacity ?? 'none',transform:markStyle?.transform ?? 'none'};`); sampleErr != nil || value == nil {
		return fmt.Errorf("compact icon fade handoff unavailable: %v", sampleErr)
	}
	value, transitionErr := nativeEval(d.main, `await new Promise(resolve=>setTimeout(resolve,35));const opacity=el=>el?Number(getComputedStyle(el).opacity):1;return Math.min(opacity(document.querySelector('.main-surface')),opacity(document.querySelector('.sidebar')));`)
	valueFloat, valueOK := value.(float64)
	if transitionErr != nil || !valueOK || valueFloat < 0.8 {
		return fmt.Errorf("expand transition blanked the surface: %v", value)
	}
	if err := nativeUntil(func() bool {
		b := d.main.ContentBounds()
		return b.Width == m.Width && b.Height == m.Height
	}); err != nil {
		state, _ := nativeEval(d.main, `return {mode:document.documentElement.dataset.youyuMode||'',transition:document.documentElement.dataset.youyuTransition||'',advanced:!!document.querySelector('.advanced-shell'),inner:{w:innerWidth,h:innerHeight}};`)
		return fmt.Errorf("expand native settle: %w (bounds=%+v state=%v)", err, d.main.ContentBounds(), state)
	}
	if err := nativeUntil(func() bool {
		value, evalErr := nativeEval(d.main, `return !!document.querySelector('.advanced-shell') && !document.documentElement.dataset.youyuTransition && Number(getComputedStyle(document.querySelector('.main-surface')).opacity) >= 0.99;`)
		return evalErr == nil && value == true
	}); err != nil {
		state, _ := nativeEval(d.main, `return {mode:document.documentElement.dataset.youyuMode||'',transition:document.documentElement.dataset.youyuTransition||'',advanced:!!document.querySelector('.advanced-shell'),opacity:getComputedStyle(document.querySelector('.main-surface')).opacity,sidebarOpacity:getComputedStyle(document.querySelector('.sidebar')).opacity,bounds:{w:innerWidth,h:innerHeight}};`)
		return fmt.Errorf("expand layout handoff: %w (state=%v)", err, state)
	}
	advanced := d.main.ContentBounds()
	if abs(advanced.Width-m.Width) > 3 || abs(advanced.Height-m.Height) > 3 {
		return fmt.Errorf("professional window lost canonical dimensions: %+v", advanced)
	}
	if minW, minH := readMainMinSize(d.main); minW > advanced.Width || minH > advanced.Height || abs(minW-advanced.Width) > 2 || abs(minH-advanced.Height) > 2 {
		return fmt.Errorf("professional minSize (%dx%d) exceeds or mismatches default size (%dx%d)", minW, minH, advanced.Width, advanced.Height)
	}
	if abs(initial.X*2+initial.Width-advanced.X*2-advanced.Width) > 2 || abs(initial.Y*2+initial.Height-advanced.Y*2-advanced.Height) > 2 {
		return fmt.Errorf("window center moved during expansion")
	}
	if err := screenshot(d.main, "mac-advanced"); err != nil {
		return err
	}
	if err := checkMacAppearance(d); err != nil {
		return err
	}
	_, err = nativeEval(d.main, `document.querySelector('.mac-mode-button').click();return true;`)
	if err != nil {
		return err
	}
	var collapseFrames []map[string]any
	if value, sampleErr := nativeEval(d.main, macChromeFrameProbe+`
const frames=[];
const started=performance.now();
while(performance.now()-started<1200){
  await new Promise(resolve=>setTimeout(resolve,16));
  const mark=document.querySelector('.easy-power-button .brand-mark-lg');
  const markRect=mark?.getBoundingClientRect();
  const markStyle=mark?getComputedStyle(mark):null;
  frames.push({w:innerWidth,h:innerHeight,mode:document.documentElement.dataset.youyuMode||'',transition:document.documentElement.dataset.youyuTransition||'',advanced:!!document.querySelector('.advanced-shell'),mark:markRect?{x:markRect.x,y:markRect.y,width:markRect.width,height:markRect.height,transform:markStyle?.transform||'none'}:null,iconOpacity:mark?Number(getComputedStyle(mark).opacity):1,opacity:Number(getComputedStyle(document.querySelector('.main-surface')).opacity),chrome:readChrome()});
}
return frames;`); sampleErr == nil {
		if encoded, ok := json.Marshal(value); ok == nil {
			_ = json.Unmarshal(encoded, &collapseFrames)
		}
	} else {
		return fmt.Errorf("collapse frame sampling failed: %w", sampleErr)
	}
	for _, frame := range collapseFrames {
		if width, ok := frame["w"].(float64); ok && width < 500 && frame["advanced"] == true {
			return fmt.Errorf("professional layout was squeezed into compact viewport: %+v", frame)
		}
		if mark, ok := frame["mark"].(map[string]any); ok {
			if transform, ok := mark["transform"].(string); ok && transform != "none" {
				return fmt.Errorf("compact icon transform changed during collapse: %+v", frame)
			}
			if width, ok := mark["width"].(float64); ok && math.Abs(width-146) > 0.5 {
				return fmt.Errorf("compact icon width changed during collapse: %+v", frame)
			}
		}
	}
	compactFadeIn := false
	for _, frame := range collapseFrames {
		width, wok := frame["w"].(float64)
		opacity, ook := frame["iconOpacity"].(float64)
		if wok && ook && width <= 380.5 && opacity > 0.95 {
			compactFadeIn = true
		}
	}
	if !compactFadeIn {
		return fmt.Errorf("compact icon did not fade in after the window settled: %+v", collapseFrames[len(collapseFrames)-min(len(collapseFrames), 12):])
	}
	value, transitionErr = nativeEval(d.main, `await new Promise(resolve=>setTimeout(resolve,35));return Number(getComputedStyle(document.querySelector('.main-surface')).opacity);`)
	valueFloat, valueOK = value.(float64)
	if transitionErr != nil || !valueOK || valueFloat < 0.8 {
		return fmt.Errorf("collapse transition blanked the surface: %v", value)
	}
	if err := nativeUntil(func() bool { b := d.main.ContentBounds(); return b.Width == 380 && b.Height == 420 }); err != nil {
		return fmt.Errorf("collapse to compact: %w", err)
	}
	if err := checkChromeFrameStability(append(expandFrames, collapseFrames...)); err != nil {
		return err
	}
	if d.main.Page().ZoomFactor() != 1 {
		return fmt.Errorf("window handoff changed whole-page zoom")
	}
	// Exercise the actual UI path while the native spring is moving in both
	// directions. The final compact state must never retain the professional DOM.
	if _, err := nativeEval(d.main, `
const modeButton=document.querySelector('.mac-mode-button');
modeButton.click();
await new Promise(resolve=>setTimeout(resolve,70));
document.querySelector('.mac-mode-button')?.click();
await new Promise(resolve=>setTimeout(resolve,900));
return true;`); err != nil {
		return fmt.Errorf("rapid UI reversal: %w", err)
	}
	if b := d.main.ContentBounds(); b.Width != 380 || b.Height != 420 {
		return fmt.Errorf("rapid UI reversal lost compact bounds: %+v", b)
	}
	if value, err := nativeEval(d.main, `return !!document.querySelector('.advanced-shell')`); err != nil || value == true {
		return fmt.Errorf("rapid UI reversal retained professional layout: %v", err)
	}
	// Retarget the actual native frame mid-flight, then snap for reduced motion.
	_, err = nativeEval(d.main, `
const first=mygo.call('Desktop.ResizeMain','advanced',true);
await new Promise(resolve=>setTimeout(resolve,60));
const second=mygo.call('Desktop.ResizeMain','easy',true);
if(await first)throw new Error('Old resize committed after retarget');
if(!await second)throw new Error('Retargeted resize did not finish');
await mygo.call('Desktop.ResizeMain','advanced',false);
await mygo.call('Desktop.ResizeMain','easy',false);
return true;`)
	if err != nil {
		return fmt.Errorf("retarget native resize: %w", err)
	}
	_, err = d.perform(context.Background(), func() (DesktopReply, error) {
		if d.frame != nil {
			return DesktopReply{}, fmt.Errorf("reduced motion left a running spring")
		}
		return DesktopReply{}, nil
	})
	if err != nil {
		return fmt.Errorf("reduced motion settle: %w", err)
	}
	// Exercise the newly bound service from an actual auxiliary caller.
	ready := make(chan struct{}, 1)
	d.notice.Page().OnDOMReady(func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	if err := d.notice.Page().LoadURL("/?native=1&view=notice"); err != nil {
		return err
	}
	select {
	case <-ready:
	case <-time.After(15 * time.Second):
		return fmt.Errorf("focused notice load timed out")
	}
	if _, err := nativeEval(d.notice, `
try {await mygo.call('Core.Invoke','snapshot',{});}catch(error){if(String(error).includes('permission denied'))return true;throw error;}
throw new Error('Auxiliary window could access core');`); err != nil {
		return err
	}
	if err := screenshot(d.main, "top-drag"); err != nil {
		return err
	}
	if _, err := nativeEval(d.main, `document.querySelector('.mac-mode-button').click();return true;`); err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		value, err := nativeEval(d.main, `return !!document.querySelector('.advanced-shell') && !document.documentElement.dataset.youyuTransition;`)
		return err == nil && value == true
	}); err != nil {
		return err
	}
	if err := checkFramePresentation(d.main, ".cache/frame-presentation.json"); err != nil {
		return err
	}
	report, _ := json.MarshalIndent(map[string]any{"passed": true, "topDragMapped": true, "interactiveNoDrag": true, "auxiliaryCoreDenied": true, "compactSize": initial, "professionalSize": advanced, "centerStable": true, "interruptionChecked": true, "reducedMotionChecked": true, "nativeToolbar": true, "lightDarkChecked": true, "segmentedSelectionChecked": true, "glassPopoverChecked": true, "transitionSurfaceNeverBlanked": true, "professionalGeometryStableFromFirstFrame": true, "transitionFramesChecked": len(expandFrames) + len(collapseFrames)}, "", "  ")
	if err := os.WriteFile(".cache/focused-result.json", append(report, '\n'), 0600); err != nil {
		return err
	}
	fmt.Printf("Focused native check passed: %v; auxiliary core access denied.\n", value)
	return nil
}

const macChromeFrameProbe = `
const readWorkspace = () => document.querySelector('.advanced-shell')
  ? ['.main-surface', '.sidebar', '.connection-card'].map(selector => {
      const box=document.querySelector(selector).getBoundingClientRect();
      return [box.left, box.top, box.width, box.height].map(value=>Math.round(value*2)/2);
    })
  : null;
const readChrome = () => ['.mac-mode-button', '.user-notice-layer.main .user-notice-banner'].map(selector => {
  const box = document.querySelector(selector)?.getBoundingClientRect();
  return box ? [innerWidth - box.right, box.top, box.width, box.height] : null;
});
`

func checkChromeFrameStability(frames []map[string]any) error {
	if len(frames) == 0 {
		return fmt.Errorf("missing chrome transition frames")
	}
	reference, _ := frames[0]["chrome"].([]any)
	for _, frame := range frames {
		chrome, _ := frame["chrome"].([]any)
		if len(reference) != 2 || len(chrome) != 2 {
			return fmt.Errorf("mode button or warning missing during resize")
		}
		for i, values := range chrome {
			box, _ := values.([]any)
			target, _ := reference[i].([]any)
			if len(box) != 4 || len(target) != 4 {
				return fmt.Errorf("mode button or warning disappeared during resize")
			}
			for j, dimension := range box {
				if math.Abs(dimension.(float64)-target[j].(float64)) > 1 {
					return fmt.Errorf("mode button or warning moved relative to the window edge: %v → %v", target, box)
				}
			}
		}
	}
	return nil
}
