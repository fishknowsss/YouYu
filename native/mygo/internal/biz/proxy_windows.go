package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Order matters: take ownership of the destination before enabling the proxy.
var proxyFields = windowsProxyFields

type proxyValue struct {
	Kind   uint32 `json:"kind"` // zero means the registry value was absent
	Text   string `json:"text,omitempty"`
	Number uint32 `json:"number,omitempty"`
}

const maxProxyJournal = 1 << 20

type proxyJournal struct {
	Version  int                   `json:"version"`
	Port     int                   `json:"port"`
	Previous map[string]proxyValue `json:"previous"`
	Claimed  int                   `json:"claimed"`
}

func proxyTarget(port int) map[string]proxyValue {
	exclusions := []string{"localhost", "127.*", "10.*"}
	for n := 16; n <= 31; n++ {
		exclusions = append(exclusions, fmt.Sprintf("172.%d.*", n))
	}
	exclusions = append(exclusions, "192.168.*", "*.local", "*.lan", "*.cn", "*.qq.com", "*.tencent.com", "*.weixin.qq.com", "*.wechat.com", "*.alipay.com", "*.taobao.com", "*.tmall.com", "*.jd.com", "*.bilibili.com", "<local>")
	return map[string]proxyValue{
		"ProxyEnable":   {Kind: registry.DWORD, Number: 1},
		"ProxyServer":   {Kind: registry.SZ, Text: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))},
		"ProxyOverride": {Kind: registry.SZ, Text: strings.Join(exclusions, ";")},
	}
}

func notifyWinINET() error {
	set := windows.NewLazySystemDLL("wininet.dll").NewProc("InternetSetOptionW")
	if err := set.Find(); err != nil {
		return err
	}
	for _, option := range []uintptr{39, 37} { // SETTINGS_CHANGED, REFRESH
		if ok, _, err := set.Call(0, option, 0, 0); ok == 0 {
			return fmt.Errorf("通知系统刷新代理失败: %w", err)
		}
	}
	return nil
}

func readProxyValue(key registry.Key, name string) (proxyValue, error) {
	var v proxyValue
	var err error
	if name == "ProxyEnable" {
		var n uint64
		n, v.Kind, err = key.GetIntegerValue(name)
		v.Number = uint32(n)
	} else {
		v.Text, v.Kind, err = key.GetStringValue(name)
	}
	if errors.Is(err, registry.ErrNotExist) {
		return proxyValue{}, nil
	}
	if err != nil || v.Kind == 0 || !v.valid(name) {
		return proxyValue{}, errors.New("无法安全读取系统代理设置")
	}
	return v, nil
}

func (v proxyValue) valid(name string) bool {
	if v.Kind == 0 {
		return v == proxyValue{}
	}
	if name == "ProxyEnable" {
		return v.Kind == registry.DWORD && v.Text == ""
	}
	return (v.Kind == registry.SZ || v.Kind == registry.EXPAND_SZ) && v.Number == 0 && !strings.ContainsRune(v.Text, 0)
}

func writeProxyValue(key registry.Key, name string, v proxyValue) error {
	var err error
	switch v.Kind {
	case 0:
		err = key.DeleteValue(name)
	case registry.DWORD:
		err = key.SetDWordValue(name, v.Number)
	case registry.SZ:
		err = key.SetStringValue(name, v.Text)
	case registry.EXPAND_SZ:
		err = key.SetExpandStringValue(name, v.Text)
	default:
		return errors.New("系统代理记录类型无效")
	}
	if err != nil {
		return fmt.Errorf("写入系统代理字段 %s 失败: %w", name, err)
	}
	if got, err := readProxyValue(key, name); err != nil || got != v {
		return errors.New("系统代理设置校验失败")
	}
	return nil
}

func (p *windowsPlatformAdapter) EnableSystemProxy(ctx context.Context, path string, port int) error {
	if port < 1 || port > 65535 {
		return errors.New("代理端口无效")
	}
	if err := p.RestoreSystemProxy(ctx, path); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, p.proxyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("无法打开系统代理设置: %w", err)
	}
	defer key.Close()
	rec := proxyJournal{Version: 3, Port: port, Previous: make(map[string]proxyValue)}
	for _, name := range proxyFields {
		if rec.Previous[name], err = readProxyValue(key, name); err != nil {
			return err
		}
	}
	target := proxyTarget(port)
	for i, name := range proxyFields {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Unchanged values already restore to themselves. Do not force
		// another durable write or rewrite their registry entries.
		if rec.Previous[name] == target[name] {
			continue
		}
		// Write ahead. A crash between this write and the registry write is
		// harmless because restore compares the live value with our target.
		rec.Claimed = i + 1
		data, err := json.Marshal(rec)
		if err != nil || len(data) > maxProxyJournal || writeFileAtomic(path, data) != nil {
			return errors.New("无法保存系统代理恢复记录")
		}
		if current, err := readProxyValue(key, name); err != nil || current != rec.Previous[name] {
			return errors.New("系统代理设置已被其他程序修改")
		}
		if err = writeProxyValue(key, name, target[name]); err != nil {
			return err
		}
	}
	if err = p.notify(); err != nil {
		return err
	}
	for _, name := range proxyFields {
		if current, err := readProxyValue(key, name); err != nil || current != target[name] {
			return errors.New("系统代理未生效，请检查其他代理程序")
		}
	}
	return nil
}

// Refresh WinINET only while the live endpoint still belongs to this session.
// Never rewrite the override list, PAC or another application's settings.
func (p *windowsPlatformAdapter) RefreshSystemProxy(ctx context.Context, port int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, p.proxyKey, registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("无法读取系统代理: %w", err)
	}
	defer key.Close()
	server, err := readProxyValue(key, "ProxyServer")
	if err != nil {
		return err
	}
	enable, err := readProxyValue(key, "ProxyEnable")
	if err != nil {
		return err
	}
	if server.Text != net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) || enable.Number != 1 {
		return errors.New("系统代理已更改，请停止后重新连接")
	}
	return p.notify()
}

func (p *windowsPlatformAdapter) RestoreSystemProxy(ctx context.Context, path string) error {
	data, err := regularFile(path, maxProxyJournal)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("无法读取系统代理恢复记录")
	}
	var rec proxyJournal
	bad := errors.New("系统代理恢复记录异常，已保留原件")
	if json.Unmarshal(data, &rec) != nil || rec.Version != 3 || rec.Port < 1 || rec.Port > 65535 || rec.Claimed < 1 || rec.Claimed > len(proxyFields) {
		return bad
	}
	for _, name := range proxyFields {
		if prev, ok := rec.Previous[name]; !ok || !prev.valid(name) {
			return bad
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, p.proxyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("无法恢复系统代理: %w", err)
	}
	defer key.Close()
	target := proxyTarget(rec.Port)
	restored := map[string]proxyValue{}
	// Restore in reverse order (ProxyEnable -> ProxyOverride -> ProxyServer)
	// so traffic never observes an enabled proxy with a cleared destination.
	for _, name := range windowsProxyRestoreFields(rec.Claimed) {
		current, err := readProxyValue(key, name)
		if err != nil {
			return err
		}
		if current != target[name] || current == rec.Previous[name] {
			continue
		}
		if name == "ProxyEnable" {
			// A new user-selected proxy must retain the user's enable flag.
			server, err := readProxyValue(key, "ProxyServer")
			if err != nil {
				return err
			}
			if server != target["ProxyServer"] && server != rec.Previous["ProxyServer"] {
				continue
			}
		}
		if err = writeProxyValue(key, name, rec.Previous[name]); err != nil {
			return err
		}
		restored[name] = rec.Previous[name]
	}
	// Also notify on retry when a preceding attempt wrote the values but
	// WinINET did not acknowledge the change.
	if err = p.notify(); err != nil {
		return err
	}
	for name, v := range restored {
		if got, err := readProxyValue(key, name); err != nil || got != v {
			return errors.New("系统代理恢复未完成，请重试")
		}
	}
	if err = os.Remove(path); err != nil {
		return errors.New("无法清理系统代理恢复记录")
	}
	return nil
}
