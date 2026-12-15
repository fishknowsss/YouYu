//go:build youyucheck

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// An explicitly requested local acceptance session uses an ephemeral account
// and the production service, system preferences and signed XPC client.

func checkLiveNetwork() {
	commandLines := make(chan string)
	go func() {
		defer close(commandLines)
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			commandLines <- scanner.Text()
		}
	}()
	call := func(method string, args ...any) (json.RawMessage, error) {
		if args == nil {
			args = []any{}
		}
		input, err := json.Marshal(args)
		if err != nil {
			return nil, err
		}
		return service.call(context.Background(), method, input)
	}
	initialRegistration := tunnelRegistration()
	requestedRegistration := false
	defer func() {
		if _, err := call("stop"); err != nil {
			fmt.Println("LIVE stop-failed")
		}
		// A newly installed bundle can initially report notFound (3), as well as notRegistered (0).
		if requestedRegistration && (initialRegistration == 0 || initialRegistration == 3) && (tunnelRegistration() == 1 || tunnelRegistration() == 2) {
			if err := tunnelCall("unregister-check", 0); err != nil {
				fmt.Println("LIVE unregister-failed")
			}
		}
		mygo.App.Quit()
	}()
	if _, err := call("setCloudEnabled", true); err != nil {
		fmt.Println("LIVE enable-failed")
		return
	}
	_, err := call("registerTrafficIdentity", map[string]string{"name": "本机验收", "passphrase": "local-only"})
	if err != nil {
		fmt.Println("LIVE registration-failed")
		return
	}
	fmt.Printf("LIVE ready registration=%d profile=%s\n", initialRegistration, dataDir)
	// A disconnected operator cannot leave the temporary profile installed.
	timeout := time.NewTimer(4 * time.Minute)
	defer timeout.Stop()
	for {
		select {
		case <-timeout.C:
			fmt.Println("LIVE timeout")
			return
		case line, ok := <-commandLines:
			if !ok || line == "quit" {
				return
			}
			var value json.RawMessage
			switch line {
			case "remove-test-registration":
				// Explicit rollback of a previous acceptance session. The app holds
				// the single-instance lock and must release its network state first.
				if _, err = call("stop"); err == nil {
					err = tunnelCall("unregister-check", 0)
				}
			case "registration":
				fmt.Printf("LIVE registration %d\n", tunnelRegistration())
				continue
			case "authorize":
				requestedRegistration = true
				err = tunnelCall("authorize", 0)
			case "proxy", "tun":
				if line == "tun" && tunnelRegistration() != 1 {
					err = errors.New("请先完成 TUN 授权")
					break
				}
				_, err = call("saveSettings", map[string]bool{"tunEnabled": line == "tun"}, "advanced-save")
				if err == nil {
					value, err = call("start")
				}
			case "status":
				value, err = call("getSnapshot")
			case "stop":
				value, err = call("stop")
			default:
				err = errors.New("unknown test action")
			}
			if err != nil {
				fmt.Printf("LIVE %s failed: %s\n", line, err)
				continue
			}
			if value != nil {
				var s struct {
					Status   string
					Features struct {
						TUN bool `json:"tunEnabled"`
					}
					Runtime struct {
						Upload   int64 `json:"uploadTotal"`
						Download int64 `json:"downloadTotal"`
					}
				}
				if json.Unmarshal(value, &s) != nil {
					fmt.Printf("LIVE %s invalid response\n", line)
					continue
				}
				fmt.Printf("LIVE %s %s tun=%t upload=%d download=%d\n", line, s.Status, s.Features.TUN, s.Runtime.Upload, s.Runtime.Download)
			} else {
				fmt.Printf("LIVE %s ok\n", line)
			}
		}
	}
}
func clearCheckProfile() {
	if liveNetworkCheck {
		for _, name := range []string{"proxy-ownership.plist", "system-proxy-ownership.json"} {
			if _, err := os.Stat(filepath.Join(dataDir, name)); !os.IsNotExist(err) {
				fmt.Printf("LIVE retained recovery journal in %s\n", dataDir)
				return
			}
		}
	}
	if !strings.HasPrefix(filepath.Base(dataDir), "youyu-window-") {
		return
	}
	_ = os.RemoveAll(dataDir)
}
