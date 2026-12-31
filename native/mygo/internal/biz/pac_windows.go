package biz

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	winHTTP         = windows.NewLazySystemDLL("winhttp.dll")
	openHTTP        = winHTTP.NewProc("WinHttpOpen")
	closeHTTP       = winHTTP.NewProc("WinHttpCloseHandle")
	setHTTPTimeouts = winHTTP.NewProc("WinHttpSetTimeouts")
	getProxyForURL  = winHTTP.NewProc("WinHttpGetProxyForUrl")
	pacSlots        = make(chan struct{}, 2)
	errPAC          = errors.New("系统自动代理不可用")
)

// Resolve only a configured script, after direct retrieval failed. Do not
// send subscription paths or credentials to PAC, including on redirects.
func (p *windowsPlatformAdapter) subscriptionPAC() subscriptionProxy {
	if p.inet == nil || p.inet.read == nil {
		return nil
	}
	active, err := p.inet.read()
	if err != nil || active.Number&proxyScript == 0 {
		return nil
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, p.proxyKey, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	script, _, err := key.GetStringValue("AutoConfigURL")
	if err != nil || pacDigest(script) != active.Text {
		return nil
	}
	pac, err := url.Parse(script)
	if err != nil || pac.Hostname() == "" || pac.User != nil || pac.Scheme != "https" && pac.Scheme != "http" {
		return nil
	}
	return pacProxy(script, windowsProxyForURL)
}

func pacProxy(script string, resolve func(string, string) (string, error)) subscriptionProxy {
	return func(req *http.Request) (*url.URL, error) {
		if validateFallbackProxyTarget(req.URL) != nil || req.URL.Scheme != "https" || !isAllowedSubscriptionHostname(req.URL.Hostname(), false) {
			return nil, errBlockedSubscriptionAddress
		}
		origin := (&url.URL{Scheme: req.URL.Scheme, Host: req.URL.Host, Path: "/"}).String()
		ctx, cancel := context.WithTimeout(req.Context(), 3*time.Second)
		defer cancel()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		select {
		case pacSlots <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		result := make(chan string, 1)
		go func() {
			defer func() { <-pacSlots }()
			server, err := resolve(script, origin)
			if err != nil {
				server = ""
			}
			result <- server
		}()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case servers := <-result:
			// DIRECT was already tried with the subscription address checks.
			first, _, _ := strings.Cut(servers, ";")
			if first == "" || strings.EqualFold(strings.TrimSpace(first), "DIRECT") {
				return nil, errPAC
			}
			address, err := parseWindowsProxyServer(first)
			if err != nil {
				return nil, errPAC
			}
			return url.Parse(address)
		}
	}
}

func windowsProxyForURL(script, origin string) (string, error) {
	for _, proc := range []*windows.LazyProc{openHTTP, closeHTTP, setHTTPTimeouts, getProxyForURL} {
		if err := proc.Find(); err != nil {
			return "", errPAC
		}
	}
	pac, err := windows.UTF16PtrFromString(script)
	if err != nil {
		return "", errPAC
	}
	target, err := windows.UTF16PtrFromString(origin)
	if err != nil {
		return "", errPAC
	}
	session, _, _ := openHTTP.Call(0, 1, 0, 0, 0) // WINHTTP_ACCESS_TYPE_NO_PROXY
	if session == 0 {
		return "", errPAC
	}
	defer closeHTTP.Call(session)
	if ok, _, _ := setHTTPTimeouts.Call(session, 1000, 1000, 1500, 1500); ok == 0 {
		return "", errPAC
	}
	opts := struct {
		flags, detect            uint32
		script                   *uint16
		reserved                 uintptr
		reservedFlags, autoLogon uint32
	}{flags: 2, script: pac} // WINHTTP_AUTOPROXY_CONFIG_URL
	var info struct {
		access        uint32
		proxy, bypass *uint16
	}
	ok, _, _ := getProxyForURL.Call(session, uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(&opts)), uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return "", errPAC
	}
	server := takeProxyText(info.proxy)
	bypass := takeProxyText(info.bypass)
	if info.access != 3 || bypass != "" {
		return "", errPAC
	}
	return server, nil
}
