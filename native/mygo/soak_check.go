//go:build youyucheck

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"time"
)

// -soak starts the same UI, tracker and child process with a disposable
// profile. Neither the upstream nor the traffic sink leaves loopback.
func checkConnectedIdle(duration time.Duration) error {
	w := desktop.mainWindow()
	if err := nativeUntil(func() bool {
		v, e := nativeEval(w, `return !!window.youyu && !!document.querySelector(".easy-power-button")`)
		return e == nil && v == true
	}); err != nil {
		return err
	}
	v, err := nativeEval(w, fmt.Sprintf(`const s=await window.youyu.saveSettings({subscriptionUrl:%q,ruleProfile:"subscription",mode:"rule",strategy:"auto",selectedNode:null},"easy-start");return s.status==="running" && !s.cloudEnabled;`, checkSubscription))
	if err != nil || v != true {
		return fmt.Errorf("connect for soak: %v (%v)", v, err)
	}
	if err = hibernateCheckWindows(); err != nil {
		return err
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	port := engine.MixedPort()
	proxy := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
	body := make([]byte, 8192)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer sink.Close()
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	start := time.Now()
	fmt.Printf("SOAK pid=%d duration=%v\n", os.Getpid(), duration)
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	var requests int64
	for {
		if desktop.mainWindow() != nil || desktop.petWindow() != nil || desktop.noticeWindow() != nil || engine.MixedPort() != port {
			return fmt.Errorf("unexpected window or listener change")
		}
		resp, err := client.Get(sink.URL)
		if err != nil {
			return err
		}
		n, err := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if err != nil || n != int64(len(body)) || resp.StatusCode != http.StatusOK {
			return fmt.Errorf("incomplete response %d bytes status %d (%v)", n, resp.StatusCode, err)
		}
		requests++
		if requests%20 == 0 {
			client.CloseIdleConnections()
			fmt.Printf("%v requests=%d goroutines=%d\n", time.Since(start).Round(time.Second), requests, runtime.NumGoroutine())
		}
		if time.Since(start) >= duration {
			break
		}
		<-tick.C
	}
	client.CloseIdleConnections()
	if _, err = service.call(context.Background(), "stop", []byte("[]")); err != nil {
		return err
	}
	id, stats := engine.Usage()
	if id != nil || engine.MixedPort() != 0 || stats.TotalDownload < requests*int64(len(body)) {
		return fmt.Errorf("unexpected local accounting or shutdown after %d responses, bytes=%d", requests, stats.TotalDownload)
	}
	fmt.Printf("SOAK finished in %v requests=%d down=%d up=%d\n", time.Since(start).Round(time.Second), requests, stats.TotalDownload, stats.TotalUpload)
	return nil
}
