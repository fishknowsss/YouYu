package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type proxyValue struct {
	Kind   uint32 `json:"kind"` // zero means the registry value was absent
	Text   string `json:"text,omitempty"`
	Number uint32 `json:"number,omitempty"`
}

const maxProxyJournal = 1 << 20

type proxyJournal struct {
	Version             int                   `json:"version"`
	Port                int                   `json:"port"`
	Previous            map[string]proxyValue `json:"previous"`
	Claimed             int                   `json:"claimed"`
	Fingerprint         string                `json:"fingerprint,omitempty"`
	OriginalFingerprint string                `json:"originalFingerprint,omitempty"`
	Released            uint8                 `json:"released,omitempty"` // bit positions follow windowsProxyFields
	NotifyPending       bool                  `json:"notifyPending,omitempty"`
}

func proxyTarget(port int) map[string]proxyValue {
	exclusions := []string{"localhost", "127.*", "10.*"}
	for n := 16; n <= 31; n++ {
		exclusions = append(exclusions, fmt.Sprintf("172.%d.*", n))
	}
	// Keep bypass strictly to local/LAN addresses so Global Mode and user
	// custom PROXY rules are never bypassed by WinINET for public domains.
	exclusions = append(exclusions, "192.168.*", "*.local", "*.lan", "<local>")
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
	// PROXY_SETTINGS_CHANGED with an empty buffer also notifies other
	// WinINET instances. SETTINGS_CHANGED alone defers the registry check.
	var failures error
	for _, option := range []uintptr{39, 37, 95} { // SETTINGS_CHANGED, REFRESH, PROXY_SETTINGS_CHANGED
		if ok, _, err := set.Call(0, option, 0, 0); ok == 0 {
			failures = errors.Join(failures, fmt.Errorf("通知系统刷新代理失败: %w", err))
		}
	}
	return failures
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

func readProxyState(key registry.Key) (map[string]proxyValue, error) {
	state := make(map[string]proxyValue, len(windowsProxyFields)+1)
	for _, name := range windowsProxyFields {
		val, err := readProxyValue(key, name)
		if err != nil {
			return nil, err
		}
		state[name] = val
	}
	pac, err := readProxyValue(key, "AutoConfigURL")
	if err != nil {
		return nil, err
	}
	state["AutoConfigURL"] = pac
	return state, nil
}

func registryFingerprint(state map[string]proxyValue) string {
	data, _ := json.Marshal(state)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (p *windowsPlatformAdapter) proxyFingerprint(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, p.proxyKey, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	state, err := readProxyState(key)
	if err != nil {
		return "", err
	}
	value := registryFingerprint(state)
	if p.restoredFingerprint != "" && p.restoredFingerprint != value {
		return "", errors.New("系统代理已变化，请手动连接")
	}
	return value, nil
}

func (rec proxyJournal) save(path string) error {
	data, err := json.Marshal(rec)
	if err != nil || len(data) > maxProxyJournal || writeFileAtomic(path, data) != nil {
		return errors.New("无法保存系统代理恢复记录")
	}
	return nil
}

func readProxyJournal(path string) (proxyJournal, error) {
	var rec proxyJournal
	data, err := regularFile(path, maxProxyJournal)
	if err != nil {
		return rec, err
	}
	bad := errors.New("系统代理恢复记录异常，已保留原件")
	if json.Unmarshal(data, &rec) != nil || rec.Version != 3 || rec.Port < 1 || rec.Port > 65535 || rec.Claimed < 1 || rec.Claimed > len(windowsProxyFields) || rec.Released>>rec.Claimed != 0 {
		return rec, bad
	}
	for _, name := range windowsProxyFields {
		if prev, ok := rec.Previous[name]; !ok || !prev.valid(name) {
			return rec, bad
		}
	}
	return rec, nil
}

func (p *windowsPlatformAdapter) verifyOwnedProxy(ctx context.Context, path string, port int) error {
	rec, err := readProxyJournal(path)
	changed := errors.New("系统代理已更改，请停止后重新连接")
	if err != nil || rec.Port != port || rec.NotifyPending || rec.Released != 0 {
		return changed
	}
	actual, err := p.proxyFingerprint(ctx)
	if err != nil {
		return err
	}
	if actual != rec.Fingerprint {
		return changed
	}
	return nil
}

func (p *windowsPlatformAdapter) RebindSystemProxy(ctx context.Context, path string, port int) error {
	if err := p.verifyOwnedProxy(ctx, path, port); err != nil {
		return err
	}
	if err := p.notify(); err != nil {
		return err
	}
	return p.verifyOwnedProxy(ctx, path, port)
}

func (p *windowsPlatformAdapter) EnableSystemProxy(ctx context.Context, path string, port int) error {
	if port < 1 || port > 65535 {
		return errors.New("代理端口无效")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("上次的代理设置仍待恢复")
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, p.proxyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("无法打开系统代理设置: %w", err)
	}
	defer key.Close()
	previous, err := readProxyState(key)
	if err != nil {
		return err
	}
	changed := errors.New("系统代理设置已被其他程序修改")
	if expected, _ := ctx.Value(proxyFingerprintKey{}).(string); expected != "" && registryFingerprint(previous) != expected {
		return changed
	}
	original := registryFingerprint(previous)
	expected := maps.Clone(previous)
	target := proxyTarget(port)
	target["AutoConfigURL"] = previous["AutoConfigURL"]
	delete(previous, "AutoConfigURL")
	rec := proxyJournal{Version: 3, Port: port, Previous: previous, Fingerprint: registryFingerprint(target), OriginalFingerprint: original}
	for i, name := range windowsProxyFields {
		if err := ctx.Err(); err != nil {
			return err
		}
		if previous[name] == target[name] {
			continue
		}
		rec.Claimed = i + 1
		if err = rec.save(path); err != nil {
			return err
		}
		// The destination and the enable flag may be edited independently
		// between writes. Never enable another program's destination.
		if current, err := readProxyState(key); err != nil || !maps.Equal(current, expected) {
			return changed
		}
		if err = p.writeProxy(key, name, target[name]); err != nil {
			return err
		}
		expected[name] = target[name]
	}
	if rec.Claimed == 0 {
		// Keep proof for read-only checks, even if every value already matched.
		rec.Claimed = len(windowsProxyFields)
		if err = rec.save(path); err != nil {
			return err
		}
	}
	if err = p.notify(); err != nil {
		return err
	}
	if current, err := readProxyState(key); err != nil || !maps.Equal(current, expected) {
		return errors.New("系统代理未生效，请检查其他代理程序")
	}
	p.restoredFingerprint = ""
	return ctx.Err()
}

func (p *windowsPlatformAdapter) RestoreSystemProxy(ctx context.Context, path string) error {
	rec, err := readProxyJournal(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.New("系统代理恢复记录异常，已保留原件")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if rec.NotifyPending {
		err = p.notify()
	} else {
		err = p.restoreRegistry(ctx, path, rec)
	}
	if err != nil {
		return err
	}
	if err = os.Remove(path); err != nil {
		return errors.New("无法清理系统代理恢复记录")
	}
	p.restoredFingerprint = rec.OriginalFingerprint
	return nil
}

func (p *windowsPlatformAdapter) restoreRegistry(ctx context.Context, path string, rec proxyJournal) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, p.proxyKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("无法恢复系统代理: %w", err)
	}
	defer key.Close()
	target := proxyTarget(rec.Port)
	restored := map[string]proxyValue{}
	var failures error
	// Never reconnect a previously disabled destination when restoring
	// ProxyEnable failed. ProxyOverride can still be recovered independently.
	for i, name := range windowsProxyRestoreFields(rec.Claimed) {
		bit := uint8(1 << (rec.Claimed - i - 1))
		if rec.Released&bit != 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			failures = errors.Join(failures, err)
			break
		}
		if target[name] == rec.Previous[name] {
			continue
		}
		current, err := readProxyValue(key, name)
		if err != nil {
			failures = errors.Join(failures, err)
			continue
		}
		if current != target[name] {
			rec.Released |= bit
			continue
		}
		if name == "ProxyEnable" {
			server, err := readProxyValue(key, "ProxyServer")
			if err != nil {
				failures = errors.Join(failures, err)
				continue
			}
			if server != target["ProxyServer"] {
				rec.Released |= bit
				continue
			}
		}
		if name == "ProxyServer" && rec.Previous["ProxyEnable"].Number == 0 {
			enabled, err := readProxyValue(key, "ProxyEnable")
			if err != nil || enabled.Number != 0 {
				failures = errors.Join(failures, errors.New("代理尚未停用，已保留恢复记录"))
				continue
			}
		}
		if err = p.writeProxy(key, name, rec.Previous[name]); err != nil {
			failures = errors.Join(failures, err)
		}
		got, readErr := readProxyValue(key, name)
		if readErr != nil || got == target[name] {
			failures = errors.Join(failures, readErr, errors.New("系统代理恢复未完成，请重试"))
			continue
		}
		rec.Released |= bit
		if got == rec.Previous[name] {
			restored[name] = got
		}
	}
	if failures != nil {
		return errors.Join(failures, rec.save(path), p.notify())
	}
	// An acknowledgement retry must never reclaim a user's subsequent edit.
	rec.NotifyPending = true
	if err = errors.Join(rec.save(path), p.notify()); err != nil {
		return err
	}
	for name, v := range restored {
		if got, err := readProxyValue(key, name); err != nil || got != v {
			return errors.New("系统代理恢复未完成，请重试")
		}
	}
	return nil
}
