//go:build youyucheck

package main

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

// The native acceptance window uses real stores and renderer actions in an
// ephemeral account. Only its TLS activation/config endpoint is substituted.
func configureWindowFixture() (string, func(), error) {
	var server *httptest.Server
	var fixtureMu sync.Mutex
	cfg := map[string]any{"version": 1, "enabled": true, "canEditManagedConfig": true, "directRules": []string{}, "proxyRules": []string{}}
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/activate":
			fmt.Fprintf(w, `{"name":"本机验收","userId":"window-user","deviceId":"window-device","traffic":{"totalUpload":0,"totalDownload":0,"todayUpload":0,"todayDownload":0,"date":"%s"}}`, time.Now().Format("2006-01-02"))
		case "/sub":
			if liveNetworkCheck {
				w.Header().Set("Content-Type", "text/yaml")
				fmt.Fprint(w, "proxies:\n  - {name: Live Direct, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [Live Direct]}\nrules:\n  - MATCH,节点选择\n")
				return
			}
			http.NotFound(w, r)
		case "/api/config":
			if liveNetworkCheck {
				fmt.Fprintf(w, `{"config":{"version":1,"enabled":true,"ruleProfile":"subscription","subscriptionUrl":"%s/sub","directRules":[],"proxyRules":[]}}`, server.URL)
				return
			}
			fixtureMu.Lock()
			defer fixtureMu.Unlock()
			if r.Method == http.MethodPost {
				var body struct {
					SubscriptionURL string
					RuleProfile     string
				}
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					http.Error(w, "bad request", 400)
					return
				}
				if body.SubscriptionURL != "" {
					cfg["subscriptionUrl"] = body.SubscriptionURL
				}
				if body.RuleProfile != "" {
					cfg["ruleProfile"] = body.RuleProfile
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"config": cfg, "notice": UserNotice{Revision: 1, Message: "本机测试", Tone: "info", UpdatedAt: time.Now().UTC().Format(time.RFC3339), ExpiresAt: time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}})
		default:
			http.NotFound(w, r)
		}
	}))
	path := filepath.Join(dataDir, "fixture.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		server.Close()
		return "", nil, err
	}
	prevCA, hadCA := os.LookupEnv("SSL_CERT_FILE")
	_ = os.Setenv("SSL_CERT_FILE", path)
	cleanup := func() {
		if hadCA {
			_ = os.Setenv("SSL_CERT_FILE", prevCA)
		} else {
			_ = os.Unsetenv("SSL_CERT_FILE")
		}
		server.Close()
	}
	return server.URL, cleanup, nil
}

var updateFixture string

func verifyProductWindow() {
	if recoveryFixture == "1" {
		if err := verifyRecoveryWindow(); err != nil {
			fail(err)
		}
		return
	}
	reportPath := os.Getenv("YOUYU_VERIFY_MOTION_REPORT")
	if filepath.IsAbs(reportPath) {
		// Keep the isolated window eligible for display frames without taking
		// keyboard focus when it shrinks behind a foreground application.
		desktop.main.SetVisibleOnAllWorkspaces(true)
		desktop.main.SetAlwaysOnTop(true)
		desktop.main.ShowInactive()
	}
	if err := checkProductWindow(); err != nil {
		fail(err)
		return
	}
	if os.Getenv("YOUYU_VERIFY_HIBERNATE") == "1" {
		if err := verifyHibernateCycles(); err != nil {
			fail(err)
			return
		}
	}
	if filepath.IsAbs(reportPath) {
		if err := checkProductMotion(reportPath); err != nil {
			fail(err)
			return
		}
	}
	if updateFixture == "1" {
		w := desktop.main
		v, err := nativeEval(w, `const s=await window.youyu.checkForUpdates();if(s.update.status!=='available')return false;try{await window.youyu.installUpdate();return false}catch{} const a=await window.youyu.getSnapshot();return a.update.status==='failed' && a.trafficIdentity.name==='本机验收';`)
		if err != nil || v != true {
			fail(fmt.Errorf("signed update rejection: %v %v", v, err))
			return
		}
		v, err = nativeEval(w, `const s=await window.youyu.checkForUpdates();return s.update.status==='available';`)
		if err != nil || v != true {
			fail(fmt.Errorf("update recheck: %v %v", v, err))
			return
		}
		fmt.Println("Rejected wrong signature; installing signed test archive")
		go func() {
			if err := manageUpdate(context.Background(), true); err != nil {
				fail(err)
			}
		}()
		return
	}
	fmt.Println("MyGo native checks passed: local startup, role isolation, mode switch, optional cloud, five pages, updates and keyboard focus")
	mygo.App.Quit()
}
func checkProductMotion(reportPath string) error {
	if os.Getenv("YOUYU_VERIFY_MOTION_THEME") == "dark" {
		mygo.Theme.SetSource(mygo.ThemeDark)
	} else {
		mygo.Theme.SetSource(mygo.ThemeLight)
	}
	w := desktop.main
	if _, err := nativeEval(w, `document.querySelector('.nav-list button').click();return true;`); err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		value, err := nativeEval(w, `return !!document.querySelector('.mode-strip') && document.visibilityState==='visible';`)
		return err == nil && value == true
	}); err != nil {
		return fmt.Errorf("motion fixture not visible: %w", err)
	}
	if err := checkFramePresentation(w, reportPath); err != nil {
		return err
	}
	fmt.Println("Packaged WKWebView frame checks passed")
	return nil
}

func verifyHibernateCycles() error {
	// Arm hibernation after checkProductWindow verifies all 3 windows' role isolation,
	// then hide all windows, wait for hibernation, and run 10 open/hibernate cycles.
	desktop.hibernateArmed.Store(true)
	_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
		desktop.hidePetLocked(false)
		desktop.hideNoticeLocked()
		desktop.hideMainLocked()
		return DesktopReply{}, nil
	})
	if err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		return desktop.mainWindow() == nil && desktop.petWindow() == nil && desktop.noticeWindow() == nil
	}); err != nil {
		return fmt.Errorf("windows did not hibernate: main=%v pet=%v notice=%v", desktop.mainWindow() != nil, desktop.petWindow() != nil, desktop.noticeWindow() != nil)
	}
	time.Sleep(800 * time.Millisecond)
	fmt.Printf("HIBERNATED pid=%d\n", os.Getpid())

	// Recreate the pet from its tray action. Every hide must revoke the
	// previous window role and release timers, drag state and hit testing.
	for i := 0; i < 4; i++ {
		var window *mygo.Window
		_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
			desktop.showPetLocked(false)
			window = desktop.pet
			return DesktopReply{}, nil
		})
		if err != nil || window == nil {
			return fmt.Errorf("pet %d not created", i)
		}
		if err = nativeUntil(func() bool {
			v, e := nativeEval(window, `return !!document.querySelector(".pet-root .pet-sprite")&&typeof window.youyu.wavePet==="function"&&typeof window.youyu.start==="undefined"&&window.__youyuSmokeErrors.length===0;`)
			return e == nil && v == true
		}); err != nil {
			return fmt.Errorf("pet %d page missing: %w", i, err)
		}
		_, err = desktop.perform(context.Background(), func() (DesktopReply, error) {
			desktop.hidePetLocked(false)
			if desktop.pet != nil || desktop.petVisible || desktop.petReady || desktop.drag != nil || desktop.drop != nil || len(desktop.steps) > 0 || !desktop.fullscreen.next.IsZero() || desktop.roleOf(window) != "" {
				return DesktopReply{}, errors.New("hidden pet retained a native role, input or timer")
			}
			return DesktopReply{}, nil
		})
		if err != nil {
			return err
		}
	}
	fmt.Println("Pet native and renderer release passed: 4 cycles")
	const cycles = 10
	var maxReopen, totalReopen time.Duration
	for i := 0; i < cycles; i++ {
		started := time.Now()
		_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
			desktop.showMain()
			return DesktopReply{}, nil
		})
		if err != nil {
			return fmt.Errorf("cycle %d showMain: %w", i+1, err)
		}
		if err := nativeUntil(func() bool {
			w := desktop.mainWindow()
			if w == nil {
				return false
			}
			v, evalErr := nativeEval(w, `return !!document.querySelector('.advanced-shell, .easy-power-button') && window.__youyuSmokeErrors.length===0;`)
			return evalErr == nil && v == true
		}); err != nil {
			return fmt.Errorf("cycle %d reopen failed: %w", i+1, err)
		}
		elapsed := time.Since(started)
		totalReopen += elapsed
		if elapsed > maxReopen {
			maxReopen = elapsed
		}
		_, err = desktop.perform(context.Background(), func() (DesktopReply, error) {
			desktop.hideMainLocked()
			return DesktopReply{}, nil
		})
		if err != nil {
			return fmt.Errorf("cycle %d hideMain: %w", i+1, err)
		}
		if err := nativeUntil(func() bool { return desktop.mainWindow() == nil }); err != nil {
			return fmt.Errorf("cycle %d did not re-hibernate: %w", i+1, err)
		}
	}
	fmt.Printf("Hibernate passed: %d cycles, avg_reopen_ms=%d, max_reopen_ms=%d\n",
		cycles, (totalReopen / cycles).Milliseconds(), maxReopen.Milliseconds())
	return nil
}

func checkProductWindow() error {
	w := desktop.main
	until := func(body string) error {
		return nativeUntil(func() bool { v, e := nativeEval(w, body); return e == nil && v == true })
	}
	if err := until(`return !!document.querySelector('.easy-power-button') && !!window.youyu && document.documentElement.classList.contains('youyu-desktop');`); err != nil {
		state, e := nativeEval(w, `return {ready:document.readyState,title:document.querySelector("h1")?.textContent,bridge:!!window.mygo,api:!!window.youyu,errors:window.__youyuSmokeErrors,width:innerWidth,height:innerHeight,origin:location.origin};`)
		return fmt.Errorf("local home did not load: %v (%v)", state, e)
	}
	check := func(label, body string) error {
		v, e := nativeEval(w, body)
		if e != nil || v != true {
			return fmt.Errorf("%s: %v %v", label, v, e)
		}
		return nil
	}
	if err := check("first launch", `const s=await window.youyu.getSnapshot();return s.status==='stopped'&&!s.trafficIdentity&&!s.subscriptionUrl&&s.nodes.length===0&&!s.cloudEnabled&&!document.querySelector('.registration-form,.version-chip,.cloud-panel')&&document.querySelector('.easy-power-button').getBoundingClientRect().bottom<=innerHeight && window.__youyuSmokeErrors.length===0;`); err != nil {
		return err
	}
	for _, other := range []*mygo.Window{desktop.pet, desktop.notice} {
		v, err := nativeEval(other, `try{await window.mygo.call('Business.Invoke','getSnapshot','[]');return false}catch{return true}`)
		if err != nil || v != true {
			return fmt.Errorf("window permission: %v %v", v, err)
		}
	}
	// Inactive presentation allows WebKit animation frames without taking focus.
	w.ShowInactive()
	if os.Getenv("YOUYU_VERIFY_CAPTURE") == "1" {
		info, err := nativeEval(w, `return {platform:window.mygo.platform,platformAttribute:document.documentElement.dataset.platform,right:getComputedStyle(document.documentElement).getPropertyValue("--mygo-titlebar-inset-right"),mode:document.querySelector(".mac-mode-button").getBoundingClientRect().x,width:innerWidth,height:innerHeight,dpr:devicePixelRatio};`)
		if err != nil {
			return err
		}
		fmt.Printf("Window metrics: %+v, content %+v, frame %+v\n", info, w.ContentBounds(), w.Bounds())
	}
	capture := func(name string) error {
		if os.Getenv("YOUYU_VERIFY_CAPTURE") != "1" {
			return nil
		}
		time.Sleep(400 * time.Millisecond)
		return screenshot(w, "product-"+name)
	}
	if err := capture("easy"); err != nil {
		return err
	}
	if err := checkFirstUse(w, check, until); err != nil {
		return err
	}
	if err := check("mode button", `document.querySelector('.mac-mode-button').click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.advanced-shell')&&!document.documentElement.dataset.youyuTransition;`); err != nil {
		state, _ := nativeEval(w, `return {mode:document.documentElement.dataset.youyuMode,transition:document.documentElement.dataset.youyuTransition,visibility:document.visibilityState,size:[innerWidth,innerHeight],advanced:!!document.querySelector('.advanced-shell'),errors:window.__youyuSmokeErrors};`)
		return fmt.Errorf("professional layout did not settle: %v (native bounds %+v)", state, w.ContentBounds())
	}
	if err := capture("home"); err != nil {
		return err
	}
	if err := check("private entry", `const b=document.querySelector(".version-chip");b.focus();for(let i=0;i<6;i++)b.click();if(document.querySelector("dialog"))return false;b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector(".cloud-panel[open]");`); err != nil {
		return fmt.Errorf("cloud panel did not open: %w", err)
	}
	if err := check("native modal containment", `const dialog=document.querySelector('.cloud-panel');document.querySelector('.version-chip').focus();
        return dialog.matches(':modal')&&dialog.contains(document.activeElement)&&document.querySelector('.app-shell').inert&&
            !dialog.querySelector('form')&&!Array.from(document.querySelectorAll('button')).some(b=>b.textContent==="同步");`); err != nil {
		return err
	}
	if err := capture("cloud"); err != nil {
		return err
	}
	if err := check("opt in", `const b=document.querySelector(".cloud-panel .wide-button"); if (b?.textContent!=="启用") return false; b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.activeElement===document.querySelector('.registration-form input[name="name"]') && !!document.activeElement;`); err != nil {
		return err
	}
	if err := check("submit form", `
const change=(name,value)=>{const field=document.querySelector('input[name="'+name+'"]'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(field,value);field.dispatchEvent(new Event('input',{bubbles:true}));};
change('name','本机验收');change('device-name','隔离测试机'); change('registration-passphrase','local-test-only');
await new Promise(r=>setTimeout(r,20));document.querySelector('button[type="submit"]').click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.cloud-account');`); err != nil {
		return fmt.Errorf("activation did not show the cloud account")
	}
	if err := check("registered snapshot", `const s=await window.youyu.getSnapshot();return s.trafficIdentity.name==='本机验收'&&s.trafficIdentity.deviceName==='隔离测试机'&&s.remoteConfigReady===true&&s.status==='stopped';`); err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		notice := desktop.noticeWindow()
		if notice == nil {
			return false
		}
		v, err := nativeEval(notice, `return document.querySelector(".desktop-notice-root")?.textContent.includes("本机测试")`)
		return err == nil && v == true
	}); err != nil {
		return fmt.Errorf("native cloud notice missing: %w", err)
	}
	if err := check("reject renderer-authored notice", `try{await window.mygo.call("Desktop.Invoke","publishNotice",{});return false}catch{return true}`); err != nil {
		return err
	}
	if err := capture("account"); err != nil {
		return err
	}
	if err := check("sync in cloud panel", `const b=document.querySelector(".cloud-actions .wide-button");if (b?.textContent!=="同步")return false; b.click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.querySelector(".cloud-status")?.textContent==="已同步";`); err != nil {
		return fmt.Errorf("manual sync failed: %w", err)
	}
	if recoveryFixture != "1" && updateFixture != "1" {
		if err := checkManagedConfig(check, until, capture); err != nil {
			return err
		}
		if err := check("disable", `document.querySelector(".cloud-actions button").click();return true`); err != nil {
			return err
		}
		if err := until(`const s=await window.youyu.getSnapshot();return !s.cloudEnabled&&!s.trafficIdentity&&!s.userNotice&&!s.remoteSubscriptionUrl&&document.querySelector(".cloud-panel .wide-button")?.textContent==="启用"`); err != nil {
			return fmt.Errorf("did not restore local profile: %w", err)
		}
	}
	if updateFixture != "1" {
		if err := nativeUntil(func() bool {
			notice := desktop.noticeWindow()
			if notice == nil {
				return true
			}
			v, err := nativeEval(notice, `return !document.querySelector(".desktop-notice-root")?.textContent.includes("本机测试")`)
			return err == nil && v == true && !notice.IsVisible()
		}); err != nil {
			return fmt.Errorf("disabled notice persisted: %w", err)
		}
	}
	if err := check("close", `document.querySelector(".cloud-close").click();return true;`); err != nil {
		return err
	}
	if err := until(`return !document.querySelector(".cloud-panel")&&document.activeElement===document.querySelector(".version-chip");`); err != nil {
		return fmt.Errorf("version focus not restored: %w", err)
	}
	for _, label := range []string{"节点", "测试", "桌宠", "设置"} {
		title := label
		if label == "桌宠" {
			title = "桌宠预览"
		}
		if err := check(label, fmt.Sprintf(`const b=Array.from(document.querySelectorAll('.nav-list button')).find(x=>x.textContent.trim()===%q);b.focus();b.click();return document.activeElement===b;`, label)); err != nil {
			return err
		}
		if err := until(fmt.Sprintf(`return document.querySelector('.main-surface .workspace-header h1')?.textContent===%q;`, title)); err != nil {
			return fmt.Errorf("failed to route to %s", label)
		}
		if err := capture(label); err != nil {
			return err
		}
		if label == "测试" {
			if err := check("tco service row", `return Array.from(document.querySelectorAll('.test-service-name')).some(el=>el.textContent.trim()==='t.co 短链');`); err != nil {
				return err
			}
		}
	}
	if err := check("local settings", `return !Array.from(document.querySelectorAll(".settings-panel button")).some(b=>b.textContent==="同步") && !!document.querySelector(".mac-tun-control");`); err != nil {
		return err
	}
	if !mygo.Updater.Enabled() {
		if err := check("local update channel", fmt.Sprintf(`const s=await window.youyu.checkForUpdates();return s.update.updateChannel===%q&&s.update.message==='此本机版本使用手动更新';`, biz.UpdateChannel())); err != nil {
			return err
		}
	}
	if err := check("bandwidth api exposed", `return typeof window.youyu.testNodeBandwidth==='function';`); err != nil {
		return err
	}
	return check("runtime errors", `return window.__youyuSmokeErrors.length===0;`)
}

// Only the temporary recovery-test build persists this isolated profile across
// relaunches. The runner injects process exits into its own copy of the helper.
func verifyRecoveryWindow() error {
	work, err := os.Getwd()
	if err != nil {
		return err
	}
	stageFile := filepath.Join(work, "recovery-stage")
	data, err := os.ReadFile(stageFile)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	stage := string(data)
	w := desktop.main
	until := func(body string) error {
		return nativeUntil(func() bool { v, err := nativeEval(w, body); return err == nil && v == true })
	}
	head := "return document.querySelector('.renderer-snapshot-state h1')?.textContent==='本机服务已退出' && document.querySelector('.renderer-snapshot-actions button')?.textContent==='重新打开';"
	if stage == "registered" {
		err = until(`if(!document.querySelector('.easy-power-button'))return false;const s=await window.youyu.getSnapshot();return s.trafficIdentity?.name==='本机验收'&&s.status==='stopped';`)
		if err != nil {
			return fmt.Errorf("relaunch failed to restore the account: %w", err)
		}
		fmt.Println("Recovery passed: early clean exit, running service killed, both reopen buttons, saved account")
		mygo.App.Quit()
		return nil
	}
	if stage == "early" {
		if err = checkProductWindow(); err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(work, "terminate-child"), []byte("1"), 0600); err != nil {
			return err
		}
	}
	if err = until(head); err != nil {
		return fmt.Errorf("recovery button missing after %q: %w", stage, err)
	}
	next := "early"
	if stage == "early" {
		next = "registered"
	}
	if err = os.WriteFile(stageFile, []byte(next), 0600); err != nil {
		return err
	}
	_, err = nativeEval(w, `document.querySelector('.renderer-snapshot-actions button').click();return true;`)
	return err
}
