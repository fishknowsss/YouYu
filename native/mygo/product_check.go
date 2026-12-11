package main

import (
	"context"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

// The native acceptance window uses real stores and renderer actions in an
// ephemeral account. Only its TLS activation/config endpoint is substituted.
func configureWindowFixture() (string, func(), error) {
	var server *httptest.Server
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
			fmt.Fprint(w, `{"config":{"version":1,"enabled":true,"directRules":[],"proxyRules":[]}}`)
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

var updateFixture, recoveryFixture string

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
	fmt.Println("Packaged WKWebView: registration, real empty snapshot, authenticated compact and professional pages, role isolation, local update channel and keyboard focus passed")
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
	if err := until(`return document.querySelector('#registration-title')?.textContent==='使用登记' && !!window.youyu && document.documentElement.classList.contains('youyu-mac');`); err != nil {
		return fmt.Errorf("registration did not load")
	}
	check := func(label, body string) error {
		v, e := nativeEval(w, body)
		if e != nil || v != true {
			return fmt.Errorf("%s: %v %v", label, v, e)
		}
		return nil
	}
	if err := check("first launch", `const s=await window.youyu.getSnapshot();return s.status==='stopped'&&!s.trafficIdentity&&!s.subscriptionUrl&&s.nodes.length===0&&document.querySelector('button[type=submit]').getBoundingClientRect().bottom<=innerHeight && window.__youyuSmokeErrors.length===0;`); err != nil {
		return err
	}
	for _, other := range []*mygo.Window{desktop.pet, desktop.notice} {
		v, err := nativeEval(other, `try{await window.mygo.call('Business.Invoke','getSnapshot','[]');return false}catch{return true}`)
		if err != nil || v != true {
			return fmt.Errorf("window permission: %v %v", v, err)
		}
	}
	if err := check("submit form", `
const change=(name,value)=>{const field=document.querySelector('input[name="'+name+'"]'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(field,value);field.dispatchEvent(new Event('input',{bubbles:true}));};
change('name','本机验收'); change('registration-passphrase','local-test-only');
await new Promise(r=>setTimeout(r,20));document.querySelector('button[type="submit"]').click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.easy-power-button');`); err != nil {
		return fmt.Errorf("activation did not reach compact window")
	}
	if err := check("registered snapshot", `const s=await window.youyu.getSnapshot();return s.trafficIdentity.name==='本机验收'&&s.remoteConfigReady===true&&s.status==='stopped';`); err != nil {
		return err
	}
	// Inactive presentation allows WebKit animation frames without taking focus.
	w.ShowInactive()
	if err := check("mode button", `document.querySelector('.mac-mode-button').click();return true;`); err != nil {
		return err
	}
	if err := until(`return !!document.querySelector('.advanced-shell')&&!document.documentElement.dataset.youyuTransition;`); err != nil {
		state, _ := nativeEval(w, `return {mode:document.documentElement.dataset.youyuMode,transition:document.documentElement.dataset.youyuTransition,visibility:document.visibilityState,size:[innerWidth,innerHeight],advanced:!!document.querySelector('.advanced-shell'),errors:window.__youyuSmokeErrors};`)
		return fmt.Errorf("professional layout did not settle: %v (native bounds %+v)", state, w.ContentBounds())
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
		if label == "测试" {
			if err := check("tco service row", `return Array.from(document.querySelectorAll('.test-service-name')).some(el=>el.textContent.trim()==='t.co 短链');`); err != nil {
				return err
			}
		}
	}
	if !mygo.Updater.Enabled() {
		if err := check("local update channel", `const s=await window.youyu.checkForUpdates();return s.update.updateChannel==='mac-arm64'&&s.update.message==='此本机版本使用手动更新';`); err != nil {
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
