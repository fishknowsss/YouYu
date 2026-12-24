//go:build youyucheck

package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

func checkFirstUse(w *mygo.Window, check func(string, string) error, until func(string) error) error {
	bounds, area := w.Bounds(), mygo.Screen.PrimaryDisplay().WorkArea
	if bounds.Width > area.Width || bounds.Height > area.Height || bounds.X+bounds.Width < area.X || bounds.Y+bounds.Height < area.Y {
		return fmt.Errorf("first launch bounds %+v vs %+v", bounds, area)
	}
	if err := check("native caption inset", `const b=document.querySelector(".mac-mode-button").getBoundingClientRect();
const inset=parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--mygo-titlebar-inset-right"))||0;
return b.left>=0 && b.right<=innerWidth-inset && (window.mygo.platform!=="win32" || inset>0);`); err != nil {
		return err
	}
	if err := check("first use action", `document.querySelector(".easy-power-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !document.documentElement.dataset.youyuTransition && !!document.querySelector(".easy-onboarding-error") && document.activeElement?.matches('.easy-onboarding-card input[name="easy-subscription-url"]');`); err != nil {
		return fmt.Errorf("missing first-use onboarding focus: %w", err)
	}
	if err := check("first use paste nodes action", `document.querySelector(".easy-onboarding-actions .secondary-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !document.documentElement.dataset.youyuTransition && document.activeElement?.matches('.advanced-shell .subscription-editor input');`); err != nil {
		return fmt.Errorf("missing first-use subscription focus: %w", err)
	}
	if err := check("return to compact", `document.querySelector(".mac-mode-button").click();return true;`); err != nil {
		return err
	}
	return until(`return !document.documentElement.dataset.youyuTransition && !!document.querySelector(".easy-power-button") && !document.querySelector("dialog");`)
}

func verifyCoreRecovery(check func(string, string) error, until func(string) error) error {
	if liveNetworkCheck {
		return fmt.Errorf("requires isolated network settings")
	}
	if err := check("back to compact", `document.querySelector(".mac-mode-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !document.documentElement.dataset.youyuTransition && !!document.querySelector(".easy-power-button")`); err != nil {
		return err
	}
	if err := check("save local source", fmt.Sprintf(`const s=await window.youyu.saveSettings({subscriptionUrl:%q,ruleProfile:"subscription"},"advanced-save");return !!s.subscriptionUrl&&!s.cloudEnabled;`, checkSubscription)); err != nil {
		return err
	}
	if err := until(`return !document.querySelector(".easy-onboarding-card") && document.querySelector(".easy-power-button")?.ariaLabel==="一键连接";`); err != nil {
		return fmt.Errorf("local source was not rendered: %w", err)
	}
	const start = `const b=document.querySelector(".easy-power-button"); if(b.disabled)return false;b.click();return true;`
	const running = `return document.querySelector('.easy-power-button')?.dataset.connectionPhase==='running'`
	if err := verifyCanceledSubscription(check, until, start,
		`const b=document.querySelector('.easy-power-button');if(b.disabled || b.dataset.connectionPhase!=="starting" || b.ariaLabel!=="取消连接")return false;b.click();return true;`,
		`const b=document.querySelector('.easy-power-button');return b.dataset.connectionPhase==="stopped" && !b.disabled && b.ariaLabel==="一键连接";`); err != nil {
		return fmt.Errorf("cancel start: %w", err)
	}
	if err := check("connect via local UI", start); err != nil {
		return err
	}
	if err := until(running); err != nil {
		return fmt.Errorf("local UI failed to connect: %w", err)
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return fmt.Errorf("local service closed before recovery check")
	}
	if err := engine.TerminateTestCore(); err != nil {
		return err
	}
	if err := until(`return document.querySelector(".easy-power-button")?.dataset.connectionPhase==="stopped"`); err != nil {
		state, _ := nativeEval(desktop.main, `return {visibility:document.visibilityState,phase:document.querySelector(".easy-power-button")?.dataset.connectionPhase,errors:window.__youyuSmokeErrors.length};`)
		return fmt.Errorf("unexpected core exit did not reach UI: %w (%v, listener=%t)", err, state, engine.TestProxyURL() != "")
	}
	if err := check("reconnect", start); err != nil {
		return err
	}
	if err := until(running); err != nil {
		return fmt.Errorf("reconnect failed: %w", err)
	}
	desktop.openSettingsFromMenu()
	if err := until(`return !document.documentElement.dataset.youyuTransition && !!document.querySelector(".advanced-shell .settings-panel")`); err != nil {
		return fmt.Errorf("native settings event: %w", err)
	}
	if err := check("open subscription editor", `
		Array.from(document.querySelectorAll('.settings-tabs button[role="tab"]')).find(b=>b.textContent.trim()==="订阅").click();
		return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".subscription-item-actions button");`); err != nil {
		return err
	}
	if err := check("edit active subscription", `
		const edit=Array.from(document.querySelectorAll(".subscription-item-actions button")).find(b=>b.textContent.trim()==="编辑");
		if(!edit)return false;edit.click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".settings-subscription-field input");`); err != nil {
		return err
	}
	const draft = `const input=document.querySelector(".settings-subscription-field input");const saveBtn=document.querySelector('.subscription-editor button[type="submit"]');const cancelBtn=document.querySelector('.subscription-editor-actions .secondary-button');`
	if err := verifyCanceledSubscription(check, until, draft+`
		Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(input,input.value.replace("127.0.0.1","example.com")+"?replace=1");
		input.dispatchEvent(new Event("input",{bubbles:true}));
		await Promise.resolve();saveBtn.click();return true;`,
		draft+`if(cancelBtn?.textContent!=="取消保存")return false;cancelBtn.click();return true;`,
		draft+`if(saveBtn?.disabled || cancelBtn?.textContent!=="取消" || !input.value.endsWith("?replace=1"))return false;
		const state=await window.youyu.getSnapshot();
		return state.status==="running" && state.subscriptionUrl.replace("127.0.0.1","example.com")+"?replace=1"===input.value && document.querySelector(".settings-top-status")?.textContent==="已取消";`); err != nil {
		return fmt.Errorf("cancel settings replacement: %w", err)
	}
	fmt.Println("Canceled subscription replacement and retained both the active session and the edited address")
	if err := verifyNodeInteraction(check, until); err != nil {
		return err
	}
	if err := verifyConnectivityInteraction(check, until); err != nil {
		return err
	}
	if fixtureNodeCount() > 256 {
		if err := verifyNodeProgress(check, until); err != nil {
			return err
		}
	}
	if os.Getenv("YOUYU_VERIFY_APPEARANCE") == "1" {
		if err := checkDesktopAppearance(desktop); err != nil {
			return err
		}
		fmt.Println("Native light and dark window appearance passed")
	}
	if err := check("stop after recovery", `const s=await window.youyu.stop();return s.status==="stopped" && !!s.subscriptionUrl && !s.cloudEnabled;`); err != nil {
		return err
	}
	fmt.Println("Recovered the real core from the main window and opened settings through the native menu action")
	return verifySubscriptionControls(check, until)
}

func verifyCanceledSubscription(check func(string, string) error, until func(string) error, start, cancel, settled string) error {
	pauseSubscription.Store(true)
	defer pauseSubscription.Store(false)
	if err := check("start slow subscription", start); err != nil {
		return err
	}
	if err := nativeUntil(func() bool { return pendingSubscription.Load() > 0 }); err != nil {
		return fmt.Errorf("GET did not reach loopback: %w", err)
	}
	if err := check("cancel subscription", cancel); err != nil {
		return err
	}
	if err := nativeUntil(func() bool { return pendingSubscription.Load() == 0 }); err != nil {
		return fmt.Errorf("GET left running: %w", err)
	}
	return until(settled)
}

func verifySubscriptionControls(check func(string, string) error, until func(string) error) error {
	if err := check("return to nodes", `Array.from(document.querySelectorAll('.nav-list button')).find(b=>b.textContent.trim()==="节点").click();return true;`); err != nil {
		return err
	}
	const button = `const b=document.querySelector('.workspace .secondary-button:enabled');`
	const stopped = button + `return b?.textContent==="启动并更新";`
	if err := until(stopped); err != nil {
		return err
	}
	if err := check("start with fresh nodes", button+`b.click();return true;`); err != nil {
		return err
	}
	const running = `b?.textContent==="更新订阅" && !!document.querySelector(".node.active")`
	if err := until(button + "return " + running); err != nil {
		return fmt.Errorf("fresh connection failed: %w", err)
	}
	if err := verifyCanceledSubscription(check, until, button+`b.click();return true;`,
		button+`if(b?.textContent!=="取消更新")return false;b.click();return true;`,
		button+"return "+running+` && document.querySelector('.workspace .node-inline-toast')?.textContent==="已取消";`); err != nil {
		return fmt.Errorf("cancel refresh: %w", err)
	}
	if err := check("stop fresh connection", `const s=await window.youyu.stop();return s.status==="stopped"`); err != nil {
		return err
	}
	fmt.Println("Canceled slow start and refresh in the window, closed both HTTP requests and kept the active node on refresh cancellation")
	return nil
}

// Run on the real renderer and packaged core. Only the last outbound rejects
// connections, so a download error can be exercised without leaving loopback.
func verifyNodeInteraction(check func(string, string) error, until func(string) error) error {
	if err := check("open node list", `
const b = Array.from(document.querySelectorAll('.nav-list button')).find(x => x.textContent.trim()==='节点');
const obs=new MutationObserver(()=>{if(document.querySelector(".node-list .node")){obs.disconnect();performance.measure("nodesReady","nodes-open")}});
obs.observe(document.querySelector(".main-surface"),{childList:true,subtree:true});
performance.mark("nodes-open");
b.click();return true;`); err != nil {
		return err
	}
	count := fixtureNodeCount()
	ready := fmt.Sprintf(`document.querySelectorAll('.node-list .node').length===%d`, count)
	if count > 60 {
		ready = fmt.Sprintf(`document.querySelectorAll('.node-list .node').length<64 && !!document.querySelector('.node[aria-posinset="%d"][aria-setsize="%d"]')`, count, count)
	}
	if err := until(`return ` + ready + ` && document.querySelector('.node.active .node-main')?.textContent.includes('Live Direct')`); err != nil {
		return fmt.Errorf("live node catalogue: %w", err)
	}
	if err := until(`
const tabs=document.querySelector(".node-region-tabs");
if(!tabs || tabs.scrollWidth>tabs.clientWidth+1) return false;
const group=tabs.getBoundingClientRect();
return [...tabs.querySelectorAll("button")].every(b=>{
 const r=b.getBoundingClientRect();
 return r.left>=group.left-1 && r.right<=group.right+1 && b.scrollWidth<=b.clientWidth+1 && b.scrollHeight<=b.clientHeight+1;
});`); err != nil {
		sizes, _ := nativeEval(desktop.main, `return [...document.querySelectorAll('.node-region-tabs,.node-region-tabs button')].map(e=>[e.clientWidth,e.scrollWidth,e.clientHeight,e.scrollHeight,e.getBoundingClientRect().left])`)
		return fmt.Errorf("region filter viewport did not fit: %w (%v)", err, sizes)
	}
	if err := check("route selection", `
const b=document.querySelectorAll('.node-main')[1];
if(b.disabled||!b.textContent.includes("Local 001")) return false;
const obs=new MutationObserver(()=>{if(b.getAttribute("aria-pressed")==="true"&&!b.disabled){obs.disconnect();performance.measure("switched","nodes-switch")}});
obs.observe(b,{attributes:true});
performance.mark("nodes-switch");
b.focus();b.click();return true;`); err != nil {
		return err
	}
	if err := until(`const b=document.querySelectorAll('.node-main')[1]; return b?.getAttribute("aria-pressed")==="true" && !b.disabled && !b.closest(".switching")`); err != nil {
		return fmt.Errorf("UI did not settle on new route: %w", err)
	}
	if count > 256 {
		if err := check("scroll to middle", `
const list=document.querySelector(".node-list"), button=list.querySelector(".node-main");
button.focus({preventScroll:true});
await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));
list.scrollTop=list.scrollHeight/2;
return document.activeElement===button && list.scrollTop>0;`); err != nil {
			return err
		}
		if err := until(`
const list=document.querySelector(".node-list"), middle=list.querySelector('[aria-posinset="2049"] .node-main');
if(!middle?.textContent.includes("Local 2048") || !document.activeElement?.textContent.includes("Live Direct")) return false;
const rect=list.getBoundingClientRect(), row=middle.getBoundingClientRect();
return row.top>=rect.top-2 && row.bottom<=rect.bottom && list.querySelectorAll(".node").length<64;`); err != nil {
			state, _ := nativeEval(desktop.main, `const list=document.querySelector(".node-list"), row=list.querySelector('[aria-posinset="2049"] .node-main');return {focused:document.activeElement?.textContent.slice(0,30),scroll:list.scrollTop,height:list.scrollHeight,rect:list.getBoundingClientRect().toJSON(),row:row?.getBoundingClientRect().toJSON(),name:row?.textContent,count:list.querySelectorAll(".node").length}`)
			return fmt.Errorf("middle row or focus lost: %w %+v", err, state)
		}
	}
	if err := check("probe isolated reject node", fmt.Sprintf(`
const b=document.querySelector('.mac-node-bw[aria-label="测试 Local %03d 带宽"]');
if (!b || b.disabled) return false;
b.scrollIntoView({block:"nearest"});b.focus();b.click();return true;`, count-1)); err != nil {
		return err
	}
	if err := until(fmt.Sprintf(`return !!document.querySelector('.mac-node-bw.is-failed[aria-label^="测试 Local %03d 带宽"]')`, count-1)); err != nil {
		return fmt.Errorf("reject node did not fail: %w", err)
	}
	if err := check("preserved active route", `
const s=await window.youyu.getSnapshot();
return s.currentNode==="Local 001" && !s.cloudEnabled && document.querySelectorAll(".node.active").length===1 && document.querySelectorAll(".node-main")[1].getAttribute("aria-pressed")==="true";`); err != nil {
		return err
	}
	if count > 256 {
		filter := func(text string) error {
			return check("filter large list", fmt.Sprintf(`const field=document.querySelector('.node-filter');
Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(field,%q);
field.dispatchEvent(new Event('input',{bubbles:true}));return true;`, text))
		}
		if err := filter("local 2048"); err != nil {
			return err
		}
		if err := until(`return document.querySelectorAll(".node").length===1 && document.querySelector(".node-name")?.textContent.includes('Local 2048');`); err != nil {
			return fmt.Errorf("filtered large list: %w", err)
		}
		if err := filter(""); err != nil {
			return err
		}
		if err := until(`return !!document.querySelector('.node[aria-setsize="4096"]') && !!document.querySelector('.mac-node-bw.is-failed[aria-label^="测试 Local 4095 带宽"]');`); err != nil {
			return fmt.Errorf("restored large list: %w", err)
		}
	}
	metrics, err := nativeEval(desktop.main, `return "mounted="+document.querySelectorAll(".node").length+" "+["nodesReady","switched"].map(k=>k+"="+performance.getEntriesByName(k)[0].duration.toFixed(1)+"ms").join(" ")`)
	if err != nil {
		return err
	}
	fmt.Printf("Native node list: %d nodes, selected Local 001, a rejected bandwidth test preserved the route. DOM timings: %v\n", count, metrics)
	return nil
}

func verifyConnectivityInteraction(check func(string, string) error, until func(string) error) error {
	defer releaseProbe()
	if err := check("open tests", `Array.from(document.querySelectorAll(".nav-list button")).find(b=>b.textContent.trim()==="测试").click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.querySelectorAll(".route-test-body .route-test-row").length===15;`); err != nil {
		return err
	}
	if err := check("run connectivity tests", `const b=document.querySelector(".test-workspace button.wide-button");if (!b||b.disabled||b.textContent!=="测全部") return false;b.click();return true;`); err != nil {
		return err
	}
	if err := until(`const status=document.querySelectorAll(".route-test-body .test-status");return status[0]?.textContent==="可用"&&status[1]?.textContent==="测试中";`); err != nil {
		return fmt.Errorf("missing test progress event: %w", err)
	}
	releaseProbe()
	if err := until(`const rows=Array.from(document.querySelectorAll(".route-test-body .test-status"),x=>x.textContent);return rows.filter(x=>x==="可用").length===14&&rows.filter(x=>x==="受限").length===1;`); err != nil {
		return fmt.Errorf("connectivity batch: %w", err)
	}
	if err := check("return to live home", `Array.from(document.querySelectorAll(".nav-list button")).find(b=>b.textContent.trim()==="首页").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('[aria-label="可用度 优秀"]');`); err != nil {
		return fmt.Errorf("no availability on home: %w", err)
	}
	if n := probeRequests.Load(); n != 15 {
		return fmt.Errorf("expected 15 loopback requests, got %d", n)
	}
	fmt.Println("Single batch: 15 local TLS probes, streamed rows, home availability updated")
	if err := check("open nodes for automatic route", `Array.from(document.querySelectorAll(".nav-list button")).find(b=>b.textContent.trim()==="节点").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.node-auto-button:enabled');`); err != nil {
		return fmt.Errorf("missing automatic route control on nodes: %w", err)
	}
	beforeAuto := delayRequests.Load()
	if err := check("automatic route", `const b=document.querySelector(".node-auto-button");if(!b||b.getAttribute("aria-pressed")!=="false")return false;b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.node-auto-button[aria-pressed="true"]:not(:disabled)');`); err != nil {
		return fmt.Errorf("automatic choice not reflected on nodes: %w", err)
	}
	if n := delayRequests.Load() - beforeAuto; n == 0 || n > 12 {
		return fmt.Errorf("unexpected delay probes for first viable batch: %d", n)
	}
	fmt.Printf("Automatic route: %d loopback probes for %d nodes\n", delayRequests.Load()-beforeAuto, fixtureNodeCount())
	start := delayRequests.Load()
	holdDelaysAfter.Store(start + 4)
	defer holdDelaysAfter.Store(0)
	if err := check("probe one node", fixtureRows+`row("002").querySelector(".node-delay-btn").click(); return true;`); err != nil {
		return err
	}
	if err := until(fixtureRows + `return !!row("002")?.querySelector(".node-delay-btn.is-testing") &&
		!!row("001")?.querySelector(".node-main:enabled") &&
		!!row("003")?.querySelector(".node-delay-btn:enabled") &&
		!!document.querySelector('.node-filter:enabled') && !document.querySelector('.nav-list').closest('[inert]');`); err != nil {
		return fmt.Errorf("single delay did not show progress with unrelated controls available: %w", err)
	}
	if err := until(fixtureRows + `return !!row("002")?.querySelector(".node-delay-btn.is-good .node-metric-value")`); err != nil {
		return fmt.Errorf("single delay did not settle: %w", err)
	}
	if n := delayRequests.Load() - start; n != 4 {
		return fmt.Errorf("single node expected two targets with two unified-delay requests each, got %d", n)
	}
	holdDelaysAfter.Store(0)
	fmt.Println("Single delay: one node, two targets, four local requests, other controls available")
	if err := check("return to home after automatic route", `Array.from(document.querySelectorAll(".nav-list button")).find(b=>b.textContent.trim()==="首页").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.diagnostics-status');`); err != nil {
		return fmt.Errorf("missing home diagnostics after automatic route: %w", err)
	}
	if err := check("regional fallback is informative", `const d=document.querySelector('.diagnostics-status');return d?.textContent.includes('已切换到其他地区')&&!d.querySelector('.diagnostics-repair,.diagnostics-error');`); err != nil {
		return err
	}
	return nil
}

func checkManagedConfig(check func(string, string) error, until func(string) error, capture func(string) error) error {
	if err := check("switch user", `Array.from(document.querySelectorAll(".cloud-actions button")).find(b=>b.textContent==="切换用户").click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.activeElement?.matches('.registration-form input[name="name"]:not([readonly])');`); err != nil {
		return err
	}
	if err := capture("switch"); err != nil {
		return err
	}
	if err := check("cancel switch", `document.querySelector(".registration-form .secondary-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".cloud-account");`); err != nil {
		return err
	}
	if err := check("device entry", `document.querySelector('[aria-label="管理本机设备"]').click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.querySelector('[name="device-name"]')?.value==='隔离测试机' && document.querySelector('[name="name"]').readOnly;`); err != nil {
		return err
	}
	if err := capture("device"); err != nil {
		return err
	}
	if err := check("cancel device edit", `document.querySelector(".registration-form .secondary-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".cloud-account");`); err != nil {
		return err
	}
	if err := check("config entry", `const b=Array.from(document.querySelectorAll(".cloud-account button")).find(b=>b.textContent==="编辑");b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".cloud-config input");`); err != nil {
		return err
	}
	if err := capture("config"); err != nil {
		return err
	}
	if err := check("edit cloud subscription", `const field=document.querySelector(".cloud-config input");
Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(field,'https://subscription.invalid/verified');
field.dispatchEvent(new Event('input',{bubbles:true}));document.querySelectorAll(".cloud-config .mac-seg-option")[1].click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".cloud-config button[type=submit]:enabled");`); err != nil {
		return err
	}
	if err := check("save managed", `document.querySelector(".cloud-config button[type=submit]").click();return true;`); err != nil {
		return err
	}
	if err := until(`if(!document.querySelector(".cloud-account")) return false;
const s=await window.youyu.getSnapshot();return s.remoteSubscriptionUrl==="https://subscription.invalid/verified"&&s.ruleProfile==='subscription';`); err != nil {
		return fmt.Errorf("cloud settings not applied: %w", err)
	}
	return nil
}

// Sorting by latency moves a row twice during a probe.
const fixtureRows = `const row = id => document.querySelector('.node-name-text[title="Local '+id+'"]')?.closest('.node');`

func verifyNodeProgress(check func(string, string) error, until func(string) error) error {
	if err := check("open node tests", `Array.from(document.querySelectorAll(".nav-list button")).find(b=>b.textContent.trim()==="节点").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".node-list") && document.querySelector(".header-actions .wide-button:enabled")?.textContent==="全部测速";`); err != nil {
		return err
	}
	start := delayRequests.Load()
	// Six workers, two targets each. The core uses unified-delay and
	// repeats each HTTP request to measure a reused connection.
	holdDelaysAfter.Store(start + 6*2*2)
	defer holdDelaysAfter.Store(0)
	if err := check("test all nodes", `document.querySelector(".header-actions .wide-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.querySelector(".header-actions .wide-button")?.textContent==="停止" &&
Array.from(document.querySelectorAll(".node .node-delay-btn .node-metric-value")).some(d=>parseInt(d.textContent)>=40) &&
!!document.querySelector(".node .node-delay-btn.is-testing");`); err != nil {
		state, _ := nativeEval(desktop.main, `return {hidden:document.hidden, button:document.querySelector(".header-actions .wide-button")?.textContent,delays:Array.from(document.querySelectorAll(".node .node-delay-btn .node-metric-value")).slice(0,16).map(x=>x.textContent),errors:window.__youyuSmokeErrors.length};`)
		return fmt.Errorf("no intermediate latency and pending row after %d calls: %w %+v", delayRequests.Load()-start, err, state)
	}
	if err := check("select during batch", fixtureRows+`const b=row("002")?.querySelector(".node-main");if(!b||b.disabled)return false;b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return !document.querySelector(".node.switching") && document.querySelector(".node.active .node-name")?.textContent.includes("Local 002")`); err != nil {
		return err
	}
	if err := check("cancel unfinished probes", `const b=document.querySelector(".header-actions .wide-button");if(b.textContent!=="停止")return false;b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.querySelector(".header-actions .wide-button:enabled")?.textContent==="全部测速" &&
!document.querySelector(".node .node-delay-btn.is-testing") && document.querySelector(".node.active .node-name")?.textContent.includes("Local 002") && document.querySelector(".node-inline-toast")?.textContent==="已停止";`); err != nil {
		return fmt.Errorf("cancel left stale selection or tests: %w", err)
	}
	fmt.Printf("Node progress: streamed partial results, switched to Local 002 during batch, stopped after %d local probes\n", delayRequests.Load()-start)
	return check("return from node tests", `Array.from(document.querySelectorAll(".nav-list button")).find(b=>b.textContent.trim()==="首页").click();return true;`)
}

// Exercise the WebView bridge and the controls that actually present opt-in
// errors and local consent. Both the proxy and the origin belong to this run.
func checkDeliveryWindow(check func(string, string) error, until func(string) error) error {
	root := strings.TrimSuffix(checkSubscription, "/sub")
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return fmt.Errorf("missing delivery service")
	}
	forward := func(previous string) error {
		proxy := engine.TestProxyURL()
		u, err := url.Parse(proxy)
		if err != nil || u.Hostname() != "127.0.0.1" || u.Port() == "" || previous != "" && proxy != previous {
			return fmt.Errorf("lost the local listener")
		}
		client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}}
		r, err := client.Get(checkDestination)
		if err != nil {
			return fmt.Errorf("window forwarding: %w", err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusNoContent {
			return fmt.Errorf("window forwarding status %d", r.StatusCode)
		}
		return nil
	}

	if err := check("baseline settings", `const s=await window.youyu.saveSettings({mode:"global",strategy:"manual",selectedNode:"Local 001"},"advanced-save");return s.status==="stopped"&&s.mode==="global"&&s.strategy==="manual"&&!s.cloudEnabled;`); err != nil {
		return err
	}
	if err := check("compact delivery", `document.querySelector(".mac-mode-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !document.documentElement.dataset.youyuTransition && !!document.querySelector(".easy-power-button")`); err != nil {
		return err
	}
	for _, suffix := range []string{"/bad", "/missing"} {
		if err := check("reject compact start "+suffix, fmt.Sprintf(`const api=window.youyu;
			try{await api.saveSettings({subscriptionUrl:%q,mode:"rule",strategy:"auto",selectedNode:null},"easy-start");return false;}catch{}
			const s=await api.getSnapshot();return s.status!=="running" && s.subscriptionUrl===%q && s.mode==="global" && s.strategy==="manual";`, root+suffix, checkSubscription)); err != nil {
			return err
		}
	}
	const running = `const s=await window.youyu.getSnapshot();return s.status==="running"&&!s.cloudEnabled&&s.currentNode==="Local 001"&&s.mode==="global"&&s.strategy==="manual";`
	if err := check("restart original", `await window.youyu.start();`+running); err != nil {
		return err
	}
	prior := engine.TestProxyURL()
	if err := forward(prior); err != nil {
		return err
	}
	if err := check("reject running subscription", fmt.Sprintf(`try{await window.youyu.saveSettings({subscriptionUrl:%q},"advanced-save");return false}catch{}`, root+"/bad")+running); err != nil {
		return err
	}
	if err := forward(prior); err != nil {
		return err
	}
	if err := check("change source with identical body", fmt.Sprintf(`const api=window.youyu;await api.saveSettings({subscriptionUrl:%q},"advanced-save");await api.updateSubscription();`, root+"/same")+running); err != nil {
		return err
	}
	if sameRequests.Load() != 2 {
		return fmt.Errorf("replacement source requests %d", sameRequests.Load())
	}
	if err := forward(prior); err != nil {
		return err
	}
	fmt.Println("Delivery: both rejected compact starts retained manual selection. Live rollback and same-body switch forwarded via original listener")
	if err := check("advanced delivery", `document.querySelector(".mac-mode-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !document.documentElement.dataset.youyuTransition && !!document.querySelector(".version-chip");`); err != nil {
		return err
	}

	open := func() error {
		if err := check("cloud entry", `const b=document.querySelector(".version-chip");for(let i=0;i<7;i++)b.click();return true;`); err != nil {
			return err
		}
		return until(`return !!document.querySelector(".settings-cloud-tab");`)
	}
	closePanel := func() error {
		if err := check("close opt-in", `const cancel=document.querySelector(".cloud-optin-actions .secondary-button:enabled"); if(cancel){cancel.click();return true;} Array.from(document.querySelectorAll(".nav-list button")).find(b=>b.textContent.trim()==="首页").click();return true;`); err != nil {
			return err
		}
		return until(`return !document.querySelector(".settings-cloud-tab");`)
	}
	enable := func() error {
		if err := open(); err != nil {
			return err
		}
		return check("enable cloud", `const b=document.querySelector(".settings-cloud-tab .wide-button:enabled");if(b?.textContent!=="启用")return false;b.click();return true;`)
	}
	for _, suffix := range []string{"/missing", "/bad"} {
		if err := check("store policy "+suffix, fmt.Sprintf(`const api=window.youyu;
			await api.stop();await api.setCloudEnabled(true);
			const policy=await api.saveCloudConfig({subscriptionUrl:%q,ruleProfile:"subscription"});
			if(!policy.remoteConfigReady||policy.remoteSubscriptionUrl!==%q)return false;
			await api.setCloudEnabled(false);await api.start();`, root+suffix, root+suffix)+running); err != nil {
			return err
		}
		prior = engine.TestProxyURL()
		if err := enable(); err != nil {
			return err
		}
		if err := until(`const panel=document.querySelector(".settings-cloud-tab");
			const msg=panel?.querySelector(".cloud-status")?.textContent||"";
			return msg.includes("云服务")&&msg.includes("失败")&&!panel.textContent.includes("已同步")&&panel.querySelector(".wide-button:enabled")?.textContent==="启用";`); err != nil {
			msg, _ := nativeEval(desktop.main, `return document.querySelector(".cloud-status")?.textContent;`)
			return fmt.Errorf("opt-in failure %s hidden (%v): %w", suffix, msg, err)
		}
		if err := check("authorization after failed opt-in", running); err != nil {
			return err
		}
		if err := forward(prior); err != nil {
			return err
		}
		if err := closePanel(); err != nil {
			return err
		}
	}
	fmt.Println("Delivery: cached 503 and invalid subscriptions showed opt-in failure, no synced state or lost forwarding")

	if err := check("stop local connection", `return (await window.youyu.stop()).status==="stopped";`); err != nil {
		return err
	}
	// This directory is created by initProduct for -verify-window. Retain
	// the detached cache and the actual account, just as after a cache loss.
	cache := filepath.Join(dataDir, "cloud", "remote-config.json")
	if err := os.Rename(cache, cache+".held"); err != nil {
		return err
	}
	policyUnavailable.Store(true)
	defer policyUnavailable.Store(false)
	if err := enable(); err != nil {
		return err
	}
	const choice = `const b=document.querySelector(".cloud-local-choice button:enabled");
		const panel=document.querySelector(".settings-panel");
		return b?.textContent==="本机连接" && !!panel && b.getBoundingClientRect().bottom<=panel.getBoundingClientRect().bottom+1 &&
			document.querySelector(".cloud-local-choice")?.textContent.includes("停用云服务") &&
			!document.querySelector(".settings-cloud-tab").textContent.includes("已同步");`
	if err := until(choice); err != nil {
		return fmt.Errorf("no explicit local choice: %w", err)
	}
	if err := closePanel(); err != nil {
		return err
	}
	if err := check("go to home", `Array.from(document.querySelectorAll(".nav-list button")).find(b=>b.textContent.trim()==="首页").click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.querySelector(".power-button")?.textContent==="启动代理";`); err != nil {
		return err
	}
	if err := check("try managed connection", `document.querySelector(".power-button").click();return true;`); err != nil {
		return err
	}
	if err := until(`const el=document.querySelector("[data-cloud-choice]");return el?.textContent.includes("7 次")&&el.textContent.includes("停用云服务")&&!el.querySelector("button");`); err != nil {
		msg, _ := nativeEval(desktop.main, `return document.querySelector(".diagnostics-status p")?.textContent;`)
		return fmt.Errorf("missing instructions after policy failure (%v): %w", msg, err)
	}
	if err := check("no silent route", `const s=await window.youyu.getSnapshot();return s.status!=="running"&&s.cloudEnabled&&!!s.trafficIdentity&&!s.remoteConfigReady;`); err != nil {
		return err
	}
	calls := failedPolicies.Load()
	if calls == 0 || engine.TestProxyURL() != "" {
		return fmt.Errorf("managed policy bypassed")
	}
	if err := open(); err != nil {
		return err
	}
	if err := until(choice); err != nil {
		return fmt.Errorf("no local choice after 503: %w", err)
	}
	if err := check("choose local connection", `document.querySelector(".cloud-local-choice button").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !document.querySelector(".settings-cloud-tab")&&!!document.querySelector(".power-button.running");`); err != nil {
		return fmt.Errorf("local start not visible: %w", err)
	}
	if err := check("local choice preserved settings", running); err != nil {
		return err
	}
	if err := forward(""); err != nil {
		return err
	}
	if failedPolicies.Load() != calls {
		return fmt.Errorf("cloud request after opt-out")
	}
	fmt.Println("Delivery: policy 503 blocked managed start. Visible instructions, seven clicks and explicit local choice restored forwarding")
	return check("stop local connection", `return (await window.youyu.stop()).status==="stopped";`)
}
