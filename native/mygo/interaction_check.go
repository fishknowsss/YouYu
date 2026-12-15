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
