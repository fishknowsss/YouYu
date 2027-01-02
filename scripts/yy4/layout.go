package main

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	"os"
	"path/filepath"
	"time"
)

func yyLayout(w *mygo.Window) {
	name := os.Getenv("YY_INSPECT")
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("GITHUB_REPOSITORY") != "fishknowsss/YouYu" || len(name) < 3 || filepath.Base(name) != name {
		return
	}
	file := func(s string, data []byte) {
		if err := os.WriteFile(filepath.Join(os.Getenv("RUNNER_TEMP"), "frames", name+"-"+s), data, 0600); err != nil {
			panic(err)
		}
	}
	defer func() {
		if v := recover(); v != nil {
			file("error.txt", []byte(fmt.Sprint(v)))
		}
	}()
	eval := func(s string) any {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		val, e := w.Page().EvalContext(ctx, "(async()=>{"+s+"})()")
		if e != nil {
			return nil
		}
		return val
	}
	wait := func(s string) {
		for i := 0; i < 135; i++ {
			time.Sleep(90 * time.Millisecond)
			if eval(s) == true {
				return
			}
		}
		panic(s + " " + fmt.Sprint(eval("return document.body.innerText.slice(0,200)")))
	}
	time.Sleep(900 * time.Millisecond)
	wait(`return !!document.querySelector('.easy-status-capsule')&&!document.hidden;`)
	shot := func(page string) {
		time.Sleep(650 * time.Millisecond)
		layout := eval(`
  await document.fonts.ready;
  const rect = b=>[b.x,b.y,b.width,b.height];
  const names="display visibility position z-index opacity color background-color background-image box-shadow font-family font-weight font-size font-style font-feature-settings font-variant-numeric line-height letter-spacing text-rendering text-align align-items justify-content overflow-x overflow-y padding margin border-radius border-color border-width box-sizing gap grid-template-columns grid-template-rows transform transform-origin transition animation-name animation-duration filter backdrop-filter outline outline-offset fill stroke stroke-width pointer-events".split(" ");
  const attrs=st=>names.map(k=>st.getPropertyValue(k)); const rows=[],styles=[],dict=new Map();
  function take(el,parent){
   const st=getComputedStyle(el),b=el.getBoundingClientRect();if(st.display==='none')return;
   const values=attrs(st),key=JSON.stringify(values);
   if(!dict.has(key)){dict.set(key,styles.length);styles.push(values)}
   const id=rows.length;
   const text=[...el.childNodes].filter(n=>n.nodeType===3&&n.textContent.trim()).map(n=>{const r=document.createRange();r.selectNodeContents(n); return [n.textContent.slice(0,80),rect(r.getBoundingClientRect())]});
   let pseudo={};
   for(const s of ["::before","::after"]){const p=getComputedStyle(el,s);if(!["none","normal"].includes(p.content))pseudo[s]=attrs(p)}
   rows.push([parent,el.localName,el.getAttribute("class")||"",el.getAttribute("aria-label")||"",dict.get(key),rect(b),text,pseudo]);
   for(const child of el.children) take(child,id)
  }
  take(document.body,-1);
  const root=document.documentElement,cs=getComputedStyle(root);
  return JSON.stringify({width:innerWidth,height:innerHeight,dpr:devicePixelRatio,theme:root.dataset.theme,platform:root.dataset.platform,vars:Object.fromEntries(Array.from(cs).filter(n=>n.startsWith("--")).map(n=>[n,cs.getPropertyValue(n)])),fonts:[...document.fonts].map(f=>[f.family,f.weight,f.status]),names,styles,rows});
  `)
		if s, ok := layout.(string); ok {
			file(page+".json", []byte(s))
		} else {
			file(page+"-missing.txt", []byte(fmt.Sprint(layout)))
		}
		for i := 0; i < 2; i++ {
			pic, e := w.CapturePage()
			if e != nil {
				panic(e)
			}
			file(fmt.Sprintf("%s-%d.png", page, i), pic)
			if i == 0 {
				time.Sleep(145 * time.Millisecond)
			}
		}
	}
	click := func(selector string) {
		if eval(`const b=`+selector+`;if(!b||b.disabled)return false;b.click();return true`) != true {
			panic(selector)
		}
	}
	shot("easy")
 click("document.querySelector('.easy-status-capsule')")
 wait("return !!document.querySelector('.easy-fold')")
 shot("picker")
 click("document.querySelector('.easy-fold')")
 time.Sleep(500*time.Millisecond)
	click("document.querySelector('.mac-mode-button')")
	wait(`return !!document.querySelector('.advanced-shell') && !('youyuResizing' in document.documentElement.dataset) && !document.documentElement.dataset.youyuTransition`)
	shot("home")
 click("document.querySelector('.pro-utility-trigger.is-connections')")
 wait("return !!document.querySelector('.pro-connections-popover')")
 shot("preview")
 click("document.querySelector('.pro-utility-trigger.is-connections')")
 time.Sleep(350*time.Millisecond)
	for idx, key := range []string{"nodes", "test", "traffic", "connections", "pet", "settings"} {
		click(fmt.Sprintf("document.querySelectorAll('.nav-list button')[%d]", idx+1))
		shot(key)
		if idx == 0 {
			eval(`const field=document.querySelector('.node-filter'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(field,'0087');field.dispatchEvent(new Event('input',{bubbles:true}));return true`)
			shot("search")
			click("document.querySelectorAll('.node-layout-toggle button')[1]")
			shot("gridsearch")
			eval(`const field=document.querySelector('.node-filter'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(field,'');field.dispatchEvent(new Event('input',{bubbles:true}));return true`)
			shot("grid")
			click("document.querySelectorAll('.node-layout-toggle button')[0]")
			wait(`return localStorage.getItem('youyu:node-layout')==='list'`)
		}
	}
	for i, key := range []string{"subscriptions", "network", "advanced"} {
		click(fmt.Sprintf("document.querySelectorAll('.settings-tabs button[role=tab]')[%d]", i+1))
		shot(key)
	}
	click("document.querySelector('.mac-mode-button')")
	wait(`return !!document.querySelector('.easy-status-capsule')&&!('youyuResizing' in document.documentElement.dataset)`)
	click("document.querySelector('.easy-gear')")
	shot("quick")
	file("done.txt", []byte(name))
}
