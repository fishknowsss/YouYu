//go:build youyucheck

package main

import (
	"fmt"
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
	if err := until(`return !document.documentElement.dataset.youyuTransition && document.activeElement?.matches(".advanced-shell .settings-subscription-field input");`); err != nil {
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
	const start = `const b=document.querySelector(".easy-power-button"); if(b.disabled)return false;b.click();return true;`
	const running = `return document.querySelector('.easy-power-button')?.dataset.connectionPhase==='running'`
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
		return fmt.Errorf("unexpected core exit did not reach UI: %w", err)
	}
	if err := check("reconnect", start); err != nil {
		return err
	}
	if err := until(running); err != nil {
		return fmt.Errorf("reconnect failed: %w", err)
	}
	if err := check("stop after recovery", `const s=await window.youyu.stop();return s.status==="stopped" && !!s.subscriptionUrl && !s.cloudEnabled;`); err != nil {
		return err
	}
	desktop.openSettingsFromMenu()
	if err := until(`return !document.documentElement.dataset.youyuTransition && !!document.querySelector(".advanced-shell .settings-subscription-field input")`); err != nil {
		return fmt.Errorf("native settings event: %w", err)
	}
	fmt.Println("Recovered the real core from the main window and opened settings through the native menu action")
	return nil
}

func checkManagedConfig(check func(string, string) error, until func(string) error, capture func(string) error) error {
	if err := check("device entry", `document.querySelector('[aria-label="管理本机设备"]').click();return true;`); err != nil {
		return err
	}
	if err := until(`return document.querySelector('[name="device-name"]')?.value==='隔离测试机' && document.querySelector('[name="name"]').readOnly;`); err != nil {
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
