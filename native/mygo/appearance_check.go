//go:build youyucheck

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/egoist/mygo"
)

// Keep ten independent loopback streams open while the two appearances are captured.
func openConnectionRows(ctx context.Context) error {
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	proxy, err := url.Parse(engine.TestProxyURL())
	if err != nil || proxy.Hostname() != "127.0.0.1" || proxy.Port() == "" {
		return fmt.Errorf("missing local fixture proxy")
	}
	target, err := url.Parse(checkDestination)
	if err != nil || target.Hostname() != "127.0.0.1" {
		return fmt.Errorf("missing local fixture destination")
	}
	target.Path = "/open"
	client := http.Client{Timeout: 35 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, ResponseHeaderTimeout: 3 * time.Second}}
	for range 10 {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return fmt.Errorf("open connection returned %s", resp.Status)
		}
		context.AfterFunc(ctx, func() { resp.Body.Close() })
	}
	return nil
}

func checkConnectionRows(w *mygo.Window) error {
	var metrics any
	err := nativePageUntil(func(ctx context.Context) bool {
		value, err := nativeEvalContext(ctx, w, `const rows=document.querySelectorAll('.connection-row');
   const wrap=document.querySelector('.connections-table-wrap');
   if (!wrap || rows.length<10) return 'rows='+rows.length;
   const bottom=rows[9].getBoundingClientRect().bottom;
   const edge=wrap.getBoundingClientRect().bottom;
   if (bottom>edge+0.5 || wrap.scrollWidth>wrap.clientWidth+1) return {bottom,edge,width:wrap.clientWidth,scroll:wrap.scrollWidth,
     header:wrap.querySelector('thead')?.getBoundingClientRect().height,top:wrap.getBoundingClientRect().top,
     heights:Array.from(rows).slice(0,10).map(row=>row.getBoundingClientRect().height)};
   return true;`)
		if err != nil {
			metrics = err
			return false
		}
		metrics = value
		return value == true
	})
	if err != nil {
		return fmt.Errorf("active connection rows do not fit: %v: %w", metrics, err)
	}
	fmt.Println("Ten live loopback rows fit in the native window")
	return nil
}

// Exercise the actual home link and the native usage RPC in each appearance.
func checkUsageWindow(d *Desktop, theme string) error {
	if _, err := nativeEval(d.main, `document.querySelector('.traffic-average button').click();return true;`); err != nil {
		return err
	}
	if err := nativePageUntil(func(ctx context.Context) bool {
		value, err := nativeEvalContext(ctx, d.main, `const page=document.querySelector('.usage-workspace');
 if(!page?.querySelector('.usage-breakdown'))return false;
 const main=document.querySelector('.main-surface');
 return page.getBoundingClientRect().bottom<=main.getBoundingClientRect().bottom+1 &&
 [...page.querySelectorAll('section'),page,main].every(el=>el.scrollWidth<=el.clientWidth+1 && el.scrollHeight<=el.clientHeight+1);`)
		return err == nil && value == true
	}); err != nil {
		return fmt.Errorf("traffic details did not load or fit in %s: %w", theme, err)
	}
	if err := settlePresentation(d); err != nil {
		return err
	}
	if err := screenshot(d.main, "appearance-"+theme+"-traffic"); err != nil {
		return err
	}
	if _, err := nativeEval(d.main, `document.querySelector('.nav-list button').click();return true;`); err != nil {
		return err
	}
	return settlePresentation(d)
}

// App-local overrides exercise real WebView media queries without changing the
// user's system appearance. The focused check calls this only in its own app.
func checkDesktopAppearance(d *Desktop) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := openConnectionRows(ctx); err != nil {
		return err
	}
	original := mygo.Theme.Source()
	defer mygo.Theme.SetSource(original)
	for _, source := range []mygo.ThemeSource{mygo.ThemeLight, mygo.ThemeDark} {
		mygo.Theme.SetSource(source)
		dark := source == mygo.ThemeDark
		if err := nativePageUntil(func(ctx context.Context) bool {
			v, err := nativeEvalContext(ctx, d.main, `return matchMedia('(prefers-color-scheme: dark)').matches;`)
			return err == nil && v == dark
		}); err != nil {
			return fmt.Errorf("appearance %s did not reach WebView: %w", source, err)
		}
		if err := settlePresentation(d); err != nil {
			return err
		}
		_, err := nativeEval(d.main, fmt.Sprintf(`
const dark=%t;
const main=document.querySelector('.main-surface');
const style=getComputedStyle(main);
const rgb=value=>value.match(/[\d.]+/g).slice(0,3).map(Number);
const luminance=value=>rgb(value).map(v=>{v/=255;return v<=0.04045?v/12.92:((v+0.055)/1.055)**2.4;}).reduce((n,v,i)=>n+v*[0.2126,0.7152,0.0722][i],0);
const bg=luminance(style.backgroundColor);
const fg=luminance(getComputedStyle(document.querySelector('.connection-identity :is(h2, .pro-node-trigger)')).color);
const contrast=(Math.max(bg,fg)+0.05)/(Math.min(bg,fg)+0.05);
if(contrast<4.5)throw new Error('Heading contrast '+contrast);
if(dark!==(bg<0.1))throw new Error('Wrong appearance surface '+style.backgroundColor);
const bar=document.querySelector('.mac-titlebar').getBoundingClientRect();
if(bar.height<50)throw new Error('Native toolbar safe area too small');
const sidebar=document.querySelector('.sidebar');
const brand=document.querySelector('.mac-titlebar-brand');
if(!brand || brand.getBoundingClientRect().width<30 || sidebar.querySelector('.brand-lockup').getBoundingClientRect().height) throw new Error('Window brand must be in the titlebar');
if(getComputedStyle(sidebar).backgroundColor!=='rgba(0, 0, 0, 0)' || getComputedStyle(brand.closest('header')).backgroundColor!=='rgba(0, 0, 0, 0)') throw new Error('Titlebar and sidebar must show the same window surface');
if(Math.abs(main.getBoundingClientRect().top-bar.bottom)>1 || parseFloat(style.borderTopLeftRadius)<12) throw new Error('Workspace is not inset below the titlebar');
if(Math.abs(brand.getBoundingClientRect().left-document.querySelector('.connection-card').getBoundingClientRect().left)>2) throw new Error('Window brand does not align with connection card');
const baseline=document.querySelector('.sparkline-baseline').getBoundingClientRect();
const zero=document.querySelector('.telemetry-y-tick:last-child').getBoundingClientRect();
const labels=document.querySelector('.telemetry-x-axis').getBoundingClientRect();
if(baseline.width<=0 || baseline.bottom>=labels.top || Math.abs(baseline.top-(zero.top+zero.bottom)/2)>1)
  throw new Error('Throughput baseline '+baseline.top+' vs zero '+(zero.top+zero.bottom)/2+' and time labels '+labels.top);
const version=sidebar.querySelector('.version-chip').getBoundingClientRect();
const rail=sidebar.getBoundingClientRect();
if(Math.abs((rail.left + rail.right) - (version.left + version.right))>2 || !(rail.bottom-version.bottom>=20 && rail.bottom-version.bottom<=40)) throw new Error('Version is not centered and inset at the bottom of the side rail');
for (const element of document.querySelectorAll('.mode-strip > button.active')) {
  const layer=element.parentElement.querySelector('.mac-material');
  if(!layer) throw new Error('Missing selection surface');
  const probe=document.createElement('span');
  probe.style.color=getComputedStyle(layer).getPropertyValue('--mac-material-fill');
  document.body.append(probe);
  const base=luminance(getComputedStyle(probe).color);
  probe.remove();
  const label=luminance(getComputedStyle(element).color);
  if((Math.max(base,label)+0.05)/(Math.min(base,label)+0.05)<4.5) throw new Error('Selected segment contrast '+element.textContent.trim()+' '+getComputedStyle(element).color+' over '+getComputedStyle(layer).getPropertyValue('--mac-material-fill'));
}
return true;`, dark))
		if err != nil {
			return fmt.Errorf("appearance %s: %w", source, err)
		}
		if err := requireGlass(d, ".nav-list, .mode-strip, .connection-card"); err != nil {
			return fmt.Errorf("appearance %s: %w", source, err)
		}
		if err := screenshot(d.main, "appearance-"+string(source)+"-home"); err != nil {
			return err
		}
		if _, err := nativeEval(d.main, `document.querySelector('.pro-utility-trigger.is-diagnostics').click();return true;`); err != nil {
			return err
		}
		if err := captureTypography(d, string(source)+"-diagnostics", ".pro-diagnostics-popover:not([hidden]) .diagnostics-log span", ".runtime-subscription-title"); err != nil {
			return err
		}
		if _, err := nativeEval(d.main, `document.querySelector('.pro-diagnostics-popover .pro-popover-close').click();return true;`); err != nil {
			return err
		}
		if err := checkUsageWindow(d, string(source)); err != nil {
			return err
		}
		if !dark {
			for _, pair := range [][2]string{{"节点", "appearance-light-nodes"}, {"连接", "appearance-light-connections"}, {"测试", "appearance-light-test"}, {"桌宠", "appearance-light-pet"}, {"设置", "appearance-light-settings"}} {
				if _, err := nativeEval(d.main, fmt.Sprintf(`Array.from(document.querySelectorAll('.nav-list button')).find(b=>b.textContent.trim()==='%s').click();return true;`, pair[0])); err != nil {
					return err
				}
				if err := settlePresentation(d); err != nil {
					return err
				}
				if pair[0] == "连接" {
					if err := checkConnectionRows(d.main); err != nil {
						return err
					}
					if _, err := nativeEval(d.main, `
const ws=document.querySelector('.connections-workspace');
if(!ws) throw new Error('Missing connections workspace');
if(ws.scrollWidth>ws.clientWidth+1) throw new Error('Connections horizontal overflow');
const main=document.querySelector('.main-surface');
if(main.scrollWidth>main.clientWidth+1) throw new Error('Main surface horizontal overflow on connections');
const tabs=Array.from(document.querySelectorAll('.connections-subtabs button[role="tab"]'));
if(tabs.length!==2) throw new Error('Expected 2 connection sub-tabs, got '+tabs.length);
tabs[1].click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
if(ws.scrollWidth>ws.clientWidth+1) throw new Error('Connections rules sub-tab horizontal overflow');
return true;`); err != nil {
						return fmt.Errorf("connections page lint: %w", err)
					}
					if err := settlePresentation(d); err != nil {
						return err
					}
					if err := screenshot(d.main, "appearance-light-connections-rules"); err != nil {
						return err
					}
					if _, err := nativeEval(d.main, `document.querySelectorAll('.connections-subtabs button[role="tab"]')[0].click();return true;`); err != nil {
						return err
					}
					if err := settlePresentation(d); err != nil {
						return err
					}
				}
				if pair[0] == "节点" {
					if _, err := nativeEval(d.main, `
const sortBtns=Array.from(document.querySelectorAll('.mac-node-sort > button'));
if(sortBtns.length!==2 || sortBtns[0].textContent.trim()!=='默认' || sortBtns[1].textContent.trim()!=='按延迟') throw new Error('Missing node sort toggle');
const frame=()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
const list=document.querySelector('.node-list');
const nodes=(await window.youyu.getSnapshot()).nodes.filter(n=>n.name==='Live Direct'||n.name.startsWith('Local '));
const measured=nodes.filter(n=>n.delay>0 && !n.unstable && n.testState!=='failed' && n.testState!=='testing');
if(measured.length<2) throw new Error('Need two stable latency samples, got '+measured.length);
const best=measured.reduce((a,b)=>b.delay<a.delay?b:a);
const index=nodes.indexOf(best);
const assertFastest=()=>{
  const marks=list.querySelectorAll('.mac-node-fastest-mark');
  const row=marks[0]?.closest('.node');
  const name=row?.querySelector('.node-name-text')?.title;
  if(marks.length!==1 || marks[0].textContent.trim()!=='最快' || name!==best.name)
    throw new Error('Expected fastest '+best.name+' at '+best.delay+'ms, got '+name+' ('+marks.length+' marks)');
  return row;
};
// A filtered probe may leave the best reading thousands of rows offscreen.
sortBtns[0].click();
await frame();
list.scrollTop=list.scrollHeight*index/nodes.length;
await frame();
assertFastest();
list.scrollTop=0;
sortBtns[1].click();
await frame();
if(assertFastest()!==list.querySelector('.node')) throw new Error('Fastest node not first in delay order');
const realRows=Array.from(document.querySelectorAll('.node')).filter(el=>{const n=el.querySelector('.node-name')?.textContent||'';return !n.includes('自动选择') && !n.includes('自动节点');});
const delays=realRows.map(el=>parseInt(el.querySelector('.node-delay-btn .node-metric-value, .delay')?.textContent||'',10)).filter(n=>Number.isFinite(n));
for(let i=1;i<delays.length;i++){
  if(delays[i]<delays[i-1]) throw new Error('Nodes not sorted ascending by delay: '+delays.join(','));
}
sortBtns[0].click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
return true;`); err != nil {
						return fmt.Errorf("nodes page lint: %w", err)
					}
				}
				if pair[0] == "测试" {
					if _, err := nativeEval(d.main, `
const body=document.querySelector('.route-test-body');
const rows=Array.from(document.querySelectorAll('.route-test-row'));
const names=rows.map(r=>r.querySelector('.test-service-name')?.textContent?.trim());
if(names.includes('PixVerse')) throw new Error('PixVerse should be removed from Test page');
if(!names.includes('t.co 短链')) throw new Error('t.co 短链 missing; rows='+rows.length+' names='+names.join(','));
const bodyRect=body.getBoundingClientRect();
const lastRect=rows[rows.length-1].getBoundingClientRect();
if(lastRect.bottom>bodyRect.bottom+1.5) throw new Error('Test row clipped: rows='+rows.length+' bodyH='+bodyRect.height.toFixed(1)+' rowH='+rows[0].getBoundingClientRect().height.toFixed(1)+' lastBottom='+lastRect.bottom.toFixed(1)+' bodyBottom='+bodyRect.bottom.toFixed(1));
const hdr=document.querySelector('.test-workspace .workspace-header').getBoundingClientRect();
const btn=document.querySelector('.test-workspace .workspace-header .wide-button').getBoundingClientRect();
if(btn.top<hdr.top-1 || btn.bottom>hdr.bottom+1) throw new Error('Test action button clipped: btn='+JSON.stringify([btn.top,btn.bottom])+' hdr='+JSON.stringify([hdr.top,hdr.bottom]));
return true;`); err != nil {
						return fmt.Errorf("test page layout: %w", err)
					}
				}
				if pair[0] == "桌宠" {
					if _, err := nativeEval(d.main, `
const main=document.querySelector('.main-surface');
const mainRect=main.getBoundingClientRect();
const ms=getComputedStyle(main);
const scale=parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--mac-professional-scale'))||1;
const innerRight=mainRect.right-parseFloat(ms.paddingRight)*scale;
const innerBottom=mainRect.bottom-parseFloat(ms.paddingBottom)*scale;
const grid=document.querySelector('.mac-pet-gallery-grid');
const gs=getComputedStyle(grid);
if(gs.overflowX!=='visible' || gs.overflowY!=='visible') throw new Error('Pet gallery grid must use overflow:visible to avoid clipping card borders');
const cards=Array.from(document.querySelectorAll('.pet-preview-card'));
if(cards.length!==24) throw new Error('Expected 24 pet cards, got '+cards.length);
for(const card of cards){
  const r=card.getBoundingClientRect();
  if(r.right>innerRight+0.5 || r.bottom>innerBottom+0.5) throw new Error('Pet card clipped outside main-surface: '+card.getAttribute('aria-label')+' r='+JSON.stringify([r.right,r.bottom])+' limit='+JSON.stringify([innerRight,innerBottom]));
  if(mainRect.right-r.right<10) throw new Error('Pet card too close to window right edge: '+card.getAttribute('aria-label')+' margin='+(mainRect.right-r.right).toFixed(1));
  if(!card.classList.contains('is-edge-left') && !card.classList.contains('is-edge-right') && !card.classList.contains('is-edge-top')){
    const st=card.querySelector('.mac-pet-stage').getBoundingClientRect();
    const sp=card.querySelector('.pet-sprite').getBoundingClientRect();
    if(sp.top<st.top-12) throw new Error('Pet sprite clipped at top: '+card.getAttribute('aria-label'));
  }
}
return true;`); err != nil {
						return fmt.Errorf("pet page lint: %w", err)
					}
				}
				if pair[0] == "设置" {
					if _, err := nativeEval(d.main, `
const tabs=Array.from(document.querySelectorAll('.settings-tabs button[role="tab"]'));
const labels=tabs.map(t=>t.textContent.trim());
if(labels.join(',')!=='常规,订阅,网络,高级') throw new Error('Unexpected default settings tabs: '+labels.join(','));
if([...document.querySelectorAll('.settings-panel button')].some(b=>b.textContent.trim()==='同步')) throw new Error('Sync outside cloud module');
let rowHeight;
const checkFit=(name)=>{
  const panel=document.querySelector('.settings-panel');
  const body=document.querySelector('.settings-tab-body');
  if(!panel || !body) throw new Error('Missing settings panel in '+name);
  if(panel.scrollWidth>panel.clientWidth+1 || body.scrollWidth>body.clientWidth+1) throw new Error('Horizontal overflow in settings '+name);
  if(body.scrollHeight>body.clientHeight+2) throw new Error('Vertical scroll overflow in settings '+name+': '+body.scrollHeight+' > '+body.clientHeight);
  const group=body.querySelector('.settings-group');
  if(!group || group.scrollHeight>group.clientHeight+1 || group.scrollWidth>group.clientWidth+1) throw new Error('Inner settings overflow in '+name);
  for(const item of group.querySelectorAll('.settings-item-row')){
    const row=item.getBoundingClientRect();
    const control=item.querySelector('.settings-item-control').getBoundingClientRect();
    rowHeight??=row.height;
    if(Math.abs(row.height-rowHeight)>1 || Math.abs(row.top+row.bottom-control.top-control.bottom)>2)
      throw new Error('Settings row or control misaligned in '+name+' '+item.querySelector('strong').textContent);
  }
};
tabs[0].click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
checkFit('常规');
if(!document.querySelector('.settings-general-tab [role="switch"][aria-label="桌面宠物"]')) throw new Error('Missing 桌面宠物 switch in 常规');
const ucEl=document.querySelector('.settings-panel .update-copy');
if(ucEl && ucEl.textContent.includes('当前版本')) throw new Error('Update row should not repeat version number: '+ucEl.textContent);
tabs[2].click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
checkFit('网络');
if(!document.querySelector('.settings-network-tab [role="switch"][aria-label="TUN 模式"]')) throw new Error('Missing TUN switch in 网络');
if(document.querySelector('.settings-rules-row')) throw new Error('Duplicate custom rules row still present in 网络');
return true;`); err != nil {
						return fmt.Errorf("settings page lint: %w", err)
					}
					if err := settlePresentation(d); err != nil {
						return err
					}
					if err := screenshot(d.main, "appearance-light-settings-network"); err != nil {
						return err
					}
					if _, err := nativeEval(d.main, `
document.querySelectorAll('.settings-tabs button[role=tab]')[3].click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
const modal=document.querySelector('.settings-advanced-tab');
[...modal.querySelectorAll('[role=radio]')].find(b=>b.textContent==="自定义").click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
const list=modal;
for(const group of list.querySelectorAll('.settings-group')){
 if(group.scrollHeight>group.clientHeight+1||group.scrollWidth>group.clientWidth+1) throw new Error('Advanced group clipped');
}
if(!modal.querySelector('.settings-port-input') || !modal.querySelector('[aria-label="测速目标"]') || list.scrollWidth>list.clientWidth+1 || list.scrollHeight>list.clientHeight+1) throw new Error('Advanced network options overflow');
return true;`); err != nil {
						return err
					}
					if err := screenshot(d.main, "appearance-advanced-network"); err != nil {
						return err
					}
					if _, err := nativeEval(d.main, `document.querySelectorAll('.settings-tabs button[role=tab]')[2].click();return true;`); err != nil {
						return err
					}
					if _, err := nativeEval(d.main, `
const tabs=Array.from(document.querySelectorAll('.settings-tabs button[role="tab"]'));
tabs[1].click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
const subPanel=document.querySelector('.settings-panel');
if(subPanel.scrollWidth>subPanel.clientWidth+1) throw new Error('Horizontal overflow in settings 订阅');
return true;`); err != nil {
						return fmt.Errorf("settings subscription lint: %w", err)
					}
					if err := settlePresentation(d); err != nil {
						return err
					}
					if err := screenshot(d.main, "appearance-light-settings-subscription"); err != nil {
						return err
					}
					if _, err := nativeEval(d.main, `document.querySelectorAll('.settings-tabs button[role="tab"]')[0].click();return true;`); err != nil {
						return err
					}
					if err := settlePresentation(d); err != nil {
						return err
					}
				}
				if err := screenshot(d.main, pair[1]); err != nil {
					return err
				}
				if pair[0] == "设置" {
					if err := checkUpdateLayout(d, "light"); err != nil {
						return err
					}
				}
			}
			if _, err := nativeEval(d.main, `Array.from(document.querySelectorAll('.nav-list button')).find(b=>b.textContent==='首页').click();return true;`); err != nil {
				return err
			}
			if err := settlePresentation(d); err != nil {
				return err
			}
		}
	}
	// Exercise selection in the local fixture. TUN is only an unsaved form edit.
	if _, err := nativeEval(d.main, `document.querySelector('.mode-strip button:nth-of-type(2)').click();return true;`); err != nil {
		return err
	}
	if err := nativePageUntil(func(ctx context.Context) bool {
		v, err := nativeEvalContext(ctx, d.main, `const mode=document.querySelector('.mode-strip');return getComputedStyle(mode).getPropertyValue('--mac-selection').trim()==='1' && mode.querySelector('button:nth-of-type(2)').getAttribute('aria-pressed')==='true';`)
		return err == nil && v == true
	}); err != nil {
		return fmt.Errorf("segmented selection failed: %w", err)
	}
	if _, err := nativeEval(d.main, `Array.from(document.querySelectorAll('.nav-list button')).find(b=>b.textContent==='设置').click();return true;`); err != nil {
		return err
	}
	if err := nativePageUntil(func(ctx context.Context) bool {
		v, err := nativeEvalContext(ctx, d.main, `return !!document.querySelector('.settings-panel');`)
		return err == nil && v == true
	}); err != nil {
		return err
	}
	if _, err := nativeEval(d.main, `
const tabs=Array.from(document.querySelectorAll('.settings-tabs button[role="tab"]'));
if(tabs.length!==4) throw new Error('Expected 4 default tabs in Settings, got '+tabs.length);
tabs[2].click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
const tunSwitch=document.querySelector('.settings-network-tab [role="switch"][aria-label="TUN 模式"]');
if(!tunSwitch) throw new Error('Missing TUN switch in dark settings');
return true;`); err != nil {
		return err
	}
	if err := settlePresentation(d); err != nil {
		return err
	}
	if err := screenshot(d.main, "appearance-dark-settings-network"); err != nil {
		return err
	}
	if _, err := nativeEval(d.main, `
document.querySelectorAll('.settings-tabs button[role=tab]')[3].click();
await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)));
const list=document.querySelector('.settings-advanced-tab');
if(!list.querySelector('[aria-label="AI 服务出口"]')||!list.querySelector('[aria-label="优先地区"]')||!list.querySelector('[aria-label="自动故障切换"]')||list.scrollWidth>list.clientWidth+1||list.scrollHeight>list.clientHeight+1) throw new Error('Routing preferences do not fit');
for (const title of document.querySelectorAll('.settings-item-copy strong')) {
 if(+getComputedStyle(title).fontWeight>650) throw new Error('Excessive weight: '+title.textContent);
}
return true;`); err != nil {
		return err
	}
	if err := settlePresentation(d); err != nil {
		return err
	}
	if err := screenshot(d.main, "appearance-dark-advanced-network"); err != nil {
		return err
	}
	if _, err := nativeEval(d.main, `document.querySelectorAll('.settings-tabs button[role=tab]')[2].click();return true;`); err != nil {
		return err
	}
	if _, err := nativeEval(d.main, `document.querySelectorAll('.settings-tabs button[role="tab"]')[1].click();return true;`); err != nil {
		return err
	}
	if err := settlePresentation(d); err != nil {
		return err
	}
	if err := screenshot(d.main, "appearance-dark-settings-subscription"); err != nil {
		return err
	}
	if _, err := nativeEval(d.main, `document.querySelectorAll('.settings-tabs button[role="tab"]')[0].click();return true;`); err != nil {
		return err
	}
	if err := settlePresentation(d); err != nil {
		return err
	}
	if err := screenshot(d.main, "appearance-dark-settings"); err != nil {
		return err
	}
	if err := checkUpdateLayout(d, "dark"); err != nil {
		return err
	}
	for _, label := range []string{"节点", "连接", "测试", "桌宠"} {
		title := label
		if label == "桌宠" {
			title = "桌宠预览"
		}
		if _, err := nativeEval(d.main, fmt.Sprintf(`Array.from(document.querySelectorAll('.nav-list button')).find(b=>b.textContent.trim()==='%s').click();return true;`, label)); err != nil {
			return err
		}
		if err := nativePageUntil(func(ctx context.Context) bool {
			v, err := nativeEvalContext(ctx, d.main, fmt.Sprintf(`return document.querySelector('.main-surface .workspace-header h1')?.textContent===%q;`, title))
			return err == nil && v == true
		}); err != nil {
			return fmt.Errorf("dark page %s: %w", label, err)
		}
		if err := settlePresentation(d); err != nil {
			return err
		}
		if label == "节点" {
			if err := screenshot(d.main, "appearance-dark-nodes"); err != nil {
				return err
			}
		} else if label == "连接" {
			if err := checkConnectionRows(d.main); err != nil {
				return err
			}
			if err := screenshot(d.main, "appearance-dark-connections"); err != nil {
				return err
			}
			if _, err := nativeEval(d.main, `document.querySelectorAll('.connections-subtabs button[role="tab"]')[1].click();return true;`); err != nil {
				return err
			}
			if err := settlePresentation(d); err != nil {
				return err
			}
			if err := screenshot(d.main, "appearance-dark-connections-rules"); err != nil {
				return err
			}
			if _, err := nativeEval(d.main, `document.querySelectorAll('.connections-subtabs button[role="tab"]')[0].click();return true;`); err != nil {
				return err
			}
			if err := settlePresentation(d); err != nil {
				return err
			}
		} else if label == "测试" {
			if err := screenshot(d.main, "appearance-dark-test"); err != nil {
				return err
			}
		} else if label == "桌宠" {
			if err := screenshot(d.main, "appearance-dark-pet"); err != nil {
				return err
			}
		}
		if _, err := nativeEval(d.main, `
for(const element of document.querySelectorAll('.node,.connections-panel,.route-test-table,.test-summary-item,.pet-preview-card,.pet-preview-large,.pet-preview-detail,.settings-group')) {
  const color=getComputedStyle(element).backgroundColor.match(/[\d.]+/g).map(Number);
  if(color[0]>180&&color[1]>180&&color[2]>180)throw new Error('Light surface left in dark page: '+element.className);
}
return true;`); err != nil {
			return err
		}
	}
	if _, err := nativeEval(d.main, `Array.from(document.querySelectorAll('.nav-list button')).find(b=>b.textContent==='首页').click();return true;`); err != nil {
		return err
	}
	return nil
}

// Use the same state for progress events and concurrent snapshot reads. No feed or package is involved.
func checkUpdateLayout(d *Desktop, theme string) error {
	const measure = `
const rect=s=>document.querySelector('.settings-panel '+s).getBoundingClientRect();
const copy=rect('.update-copy'), text=rect('.update-copy strong'), button=rect('.settings-action-update');
const bar=document.querySelector('.update-copy [role="progressbar"]')?.getBoundingClientRect();
if(bar && (bar.width<1 || bar.left<text.right || bar.right>copy.right || Math.abs(bar.top+bar.bottom-text.top-text.bottom)>2))
  throw new Error('Update progress must sit to the right of the status');
return JSON.stringify([copy.top,copy.height,text.left,text.top,button.top,button.left,button.width]);`
	before, err := nativeEval(d.main, measure)
	if err != nil {
		return err
	}
	defer setUpdate(updateState())
	for _, state := range []desktopUpdateState{
		{Status: "checking"},
		{Status: "downloading", AvailableVersion: productVersion, Percent: 50, Transferred: 12 << 20, Total: 24 << 20},
	} {
		setUpdate(state)
		if err := nativePageUntil(func(ctx context.Context) bool {
			v, err := nativeEvalContext(ctx, d.main, fmt.Sprintf(`
const bar=document.querySelector('.update-copy [role="progressbar"]');
return !!bar && (bar.getAttribute('aria-valuenow')==='50')===%t;`, state.Status == "downloading"))
			return err == nil && v == true
		}); err != nil {
			return fmt.Errorf("update presentation %s: %w", state.Status, err)
		}
		if status, err := nativeEval(d.main, `return (await window.youyu.getSnapshot()).update.status;`); err != nil || status != state.Status {
			return fmt.Errorf("update event %s disagrees with snapshot %v: %v", state.Status, status, err)
		}
		if err := settlePresentation(d); err != nil {
			return err
		}
		after, err := nativeEval(d.main, measure)
		if err != nil {
			return err
		}
		if before != after {
			return fmt.Errorf("update controls shifted during %s: %v to %v", state.Status, before, after)
		}
		if err := screenshot(d.main, "appearance-"+theme+"-settings-"+state.Status); err != nil {
			return err
		}
	}
	return nil
}

// Compare actual glyphs at a common size without a machine-specific baseline.
func captureTypography(d *Desktop, name string, selectors ...string) error {
	if err := settlePresentation(d); err != nil {
		return err
	}
	for _, selector := range selectors {
		_, err := nativeEval(d.main, fmt.Sprintf(`
await document.fonts.ready;
const el=document.querySelector(%q);
if(!el?.getClientRects().length)throw new Error("Missing text sample");
const canvas=document.createElement("canvas");
const ctx=canvas.getContext("2d");
function render(style){
  ctx.clearRect(0,0,canvas.width,canvas.height);
  ctx.font="500 16px "+style.fontFamily;
  ctx.fillText("未配置订阅网络诊断",0,24);
  return canvas.toDataURL();
}
const style=getComputedStyle(el,el.matches("input,textarea")?"::placeholder":null);
if(render(style)!==render(getComputedStyle(document.documentElement)))throw new Error("Inconsistent Chinese glyphs in "+style.fontFamily);
return true;`, selector))
		if err != nil {
			return fmt.Errorf("%s typography: %w", selector, err)
		}
	}
	return screenshot(d.main, "appearance-"+name)
}

func settlePresentation(d *Desktop) error {
	_, err := nativeEval(d.main, `
await new Promise(requestAnimationFrame);
const finite = document.getAnimations().filter(a=>a.effect.getTiming().iterations!==Infinity);
await Promise.allSettled(finite.map(a=>a.finished));
await new Promise(requestAnimationFrame);
return true;`)
	return err
}

func requireGlass(d *Desktop, selectors string) error {
	err := nativePageUntil(func(ctx context.Context) bool {
		v, err := nativeEvalContext(ctx, d.main, fmt.Sprintf(`
return %q.split(', ').every(selector => {
  const target = document.querySelector(selector);
  const layer = target?.querySelector(':scope > .mac-material');
  if (!layer || layer.getAttribute('aria-hidden') !== 'true') return false;
  if (layer.querySelector('canvas')) return false;
  const rect = layer.getBoundingClientRect();
  const cs = getComputedStyle(layer);
  const painted = cs.backgroundImage !== 'none' || (cs.backgroundColor && cs.backgroundColor !== 'rgba(0, 0, 0, 0)') || (cs.backdropFilter && cs.backdropFilter !== 'none') || (cs.webkitBackdropFilter && cs.webkitBackdropFilter !== 'none');
  return rect.width > 1 && rect.height > 1 && painted && getComputedStyle(target).visibility === 'visible';
});`, selectors))
		return err == nil && v == true
	})
	if err != nil {
		if diag, derr := nativeEval(d.main, fmt.Sprintf(`return JSON.stringify(%q.split(', ').map(s=>{const t=document.querySelector(s),l=t?.querySelector(':scope > .mac-material'),r=l?.getBoundingClientRect(),cs=l?getComputedStyle(l):null;return {s,hasL:!!l,hasCanvas:!!l?.querySelector('canvas'),w:r?.width,h:r?.height,bg:cs?.backgroundColor,bgi:cs?.backgroundImage,bf:cs?.backdropFilter||cs?.webkitBackdropFilter};}));`, selectors)); derr == nil {
			return fmt.Errorf("%w (%v)", err, diag)
		}
	}
	return err
}
