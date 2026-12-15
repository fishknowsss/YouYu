//go:build youyucheck

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/egoist/mygo"
)

//go:embed motion-check.js
var motionCheck string

func checkFramePresentation(window *mygo.Window, reportPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	defer cancel()
	value, err := window.Page().EvalContext(ctx, "(async()=>{\n"+motionCheck+"\n})()")
	if err != nil {
		state, _ := nativeEval(window, `return {step:window.__youyuFrameProbeStep,visibility:document.visibilityState,phase:document.documentElement.dataset.youyuTransition};`)
		return fmt.Errorf("native frame probe: %w (%v)", err, state)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(reportPath, append(data, '\n'), 0600); err != nil {
		return err
	}
	var report struct {
		Findings []string
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return err
	}
	if len(report.Findings) > 0 {
		return fmt.Errorf("native frame probe found %v", report.Findings)
	}
	return nil
}
