package biz

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	proxyManual          = 1 | 2 // PROXY_TYPE_DIRECT | PROXY_TYPE_PROXY
	proxyScript          = 4
	proxyDiscover        = 8
	proxyAutomatic       = proxyScript | proxyDiscover
	perConnectionOptions = 75
)

type winINETOptions struct {
	policy func() error
	read   func() (proxyValue, error)
	set    func(uint32) error
	verify func(map[string]proxyValue) error
}

var (
	errProxyManaged = errors.New("系统代理由管理员管理，请检查网络策略")
	inetDLL         = windows.NewLazySystemDLL("wininet.dll")
	inetSet         = inetDLL.NewProc("InternetSetOptionW")
	inetQuery       = inetDLL.NewProc("InternetQueryOptionW")
	userProxy       = windows.NewLazySystemDLL("winhttp.dll").NewProc("WinHttpGetIEProxyConfigForCurrentUser")
	freeProxyText   = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
)

func unmanagedProxy() error {
	const machine = `Software\Policies\Microsoft\Windows\CurrentVersion\Internet Settings`
	const panel = `Software\Policies\Microsoft\Internet Explorer\Control Panel`
	for _, p := range []struct {
		root       registry.Key
		path, name string
		machine    bool
	}{
		{registry.LOCAL_MACHINE, machine, "ProxySettingsPerUser", true},
		{registry.LOCAL_MACHINE, panel, "Proxy", false},
		{registry.LOCAL_MACHINE, panel, "Autoconfig", false},
		{registry.CURRENT_USER, panel, "Proxy", false},
		{registry.CURRENT_USER, panel, "Autoconfig", false},
	} {
		k, err := registry.OpenKey(p.root, p.path, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return errors.New("无法核验系统代理管理策略")
		}
		n, kind, err := k.GetIntegerValue(p.name)
		k.Close()
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil || kind != registry.DWORD {
			return errors.New("无法核验系统代理管理策略")
		}
		if p.machine && n == 0 || !p.machine && n != 0 {
			return errProxyManaged
		}
	}
	return nil
}

// INTERNET_PER_CONN_OPTION_LISTW with nil connection applies only to LAN.
// WinINET keeps a disabled script's URL even when HKCU hides AutoConfigURL.
type connOption struct {
	id    uint32
	value uintptr
}
type connOptions struct {
	size          uint32
	connection    *uint16
	count, failed uint32
	values        *connOption
}

func lanOptions(opts []connOption) *connOptions {
	return &connOptions{size: uint32(unsafe.Sizeof(connOptions{})), count: uint32(len(opts)), values: &opts[0]}
}

func takeProxyText(ptr *uint16) string {
	if ptr == nil {
		return ""
	}
	defer freeProxyText.Call(uintptr(unsafe.Pointer(ptr)))
	return windows.UTF16PtrToString(ptr)
}

func pacDigest(url string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(url))) }

func readAutomaticProxy() (proxyValue, error) {
	opts := [...]connOption{{id: 10}, {id: 4}} // FLAGS_UI, AUTOCONFIG_URL
	list := lanOptions(opts[:])
	size := list.size
	ok, _, _ := inetQuery.Call(0, perConnectionOptions, uintptr(unsafe.Pointer(list)), uintptr(unsafe.Pointer(&size)))
	script := takeProxyText(*(**uint16)(unsafe.Pointer(&opts[1].value)))
	if ok == 0 || opts[0].value&^(proxyManual|proxyAutomatic) != 0 {
		return proxyValue{}, errors.New("无法读取系统代理自动配置")
	}
	return proxyValue{Number: uint32(opts[0].value) & proxyAutomatic, Text: pacDigest(script)}, nil
}

func setAutomaticProxy(auto uint32) error {
	list := lanOptions([]connOption{{id: 1, value: uintptr(proxyManual | auto)}}) // FLAGS
	if ok, _, _ := inetSet.Call(0, perConnectionOptions, uintptr(unsafe.Pointer(list)), uintptr(list.size)); ok == 0 {
		return errors.New("无法切换系统代理自动配置")
	}
	return nil
}

func verifyActiveProxy(target map[string]proxyValue) error {
	var c struct {
		detect              int32
		pac, server, bypass *uint16
	}
	ok, _, _ := userProxy.Call(uintptr(unsafe.Pointer(&c)))
	pac, server, bypass := takeProxyText(c.pac), takeProxyText(c.server), takeProxyText(c.bypass)
	if ok == 0 || c.detect != 0 || pac != "" || server != target["ProxyServer"].Text || bypass != target["ProxyOverride"].Text {
		return errors.New("系统代理未应用到当前连接，请检查 VPN 或拨号设置")
	}
	return nil
}
