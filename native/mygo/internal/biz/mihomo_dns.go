package biz

import (
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"strings"
)

// Zero-bootstrap IP-direct DoH resolvers eliminate cold-start/wake DNS stall.
var (
	ipDirectDoHResolvers = []string{
		"https://223.5.5.5/dns-query",
		"https://1.12.12.12/dns-query",
	}
	defaultBootstrapDNS = []string{"223.5.5.5", "119.29.29.29"}
	stableProxyDoH      = []string{
		"https://1.1.1.1/dns-query#RULES",
		"https://8.8.8.8/dns-query#RULES",
	}
	fallbackDoHResolvers = []string{
		"https://1.1.1.1/dns-query",
		"https://8.8.8.8/dns-query",
		"system",
	}
	codexDNSDomains = []string{"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com"}

	windowsIfaceRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _().#@&+\[\]-]{0,126}$`)
	validIfaceRe   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,12}\d+$`)
	tunnelIfaceRe  = regexp.MustCompile(`(?i)^(?:(?:utun|lo|tun|tap)\d*$|loopback|wintun|youyu|mihomo|wireguard)`)
)

func ValidatePhysicalInterface(iface string) (string, error) {
	iface = strings.TrimSpace(iface)
	valid := validIfaceRe.MatchString(iface)
	if runtime.GOOS == "windows" {
		valid = windowsIfaceRe.MatchString(iface)
	}
	if !valid || tunnelIfaceRe.MatchString(iface) {
		return "", errors.New("请先连接可用的物理网络并断开其他系统隧道")
	}
	return iface, nil
}

func applyTUNConfig(cfg map[string]any, in MihomoConfigInput) {
	if !in.TUNEnabled {
		return
	}
	delete(cfg, "tun")
	cfg["interface-name"] = in.PhysicalInterface
}

func buildDNSConfig(dnsPort int, ipv6Enabled, systemFallback, smart bool) map[string]any {
	fakeIPFilter := []string{
		// Single-label hostnames, LAN, mDNS & local router portals
		"*",
		"+.lan", "+.local", "+.localhost", "+.localdomain", "+.home.arpa",
		"+.internal", "+.intranet", "+.corp", "+.arpa",
		"+.linksys.com", "+.linksyssmartwifi.com", "+.router.asus.com",
		"+.tplinkwifi.net", "+.miwifi.com", "+.ts.net",
		// Local desktop login loopback
		"localhost.ptlogin2.qq.com", "localhost.sec.qq.com", "localhost.work.weixin.qq.com",
		// Captive portal & OS connectivity checks
		"+.msftconnecttest.com", "+.msftncsi.com", "+.captive.apple.com",
		"+.connectivitycheck.gstatic.com", "+.connectivitycheck.android.com",
		"+.detectportal.firefox.com", "+.nmcheck.gnome.org", "+.network-test.debian.org",
		"+.connectivitycheck.platform.hicloud.com", "+.connect.rom.miui.com", "+.wifi.vivo.com.cn",
		// NTP time synchronization
		"+.ntp.org", "+.time.windows.com", "+.time.apple.com", "+.time-ios.apple.com",
		"+.time.asia.apple.com", "+.time.euro.apple.com", "+.time.nist.gov",
		"+.time.cloudflare.com", "+.time.google.com", "+.time.android.com",
		"+.ntp.aliyun.com", "+.ntp.tencent.com", "+.ntp.ntsc.ac.cn", "+.cn.ntp.org.cn",
		"time.*.com", "time.*.gov", "time.*.edu.cn", "time.*.apple.com",
		"ntp.*.com", "ntp1.*.com", "ntp2.*.com", "ntp3.*.com", "ntp4.*.com",
		"ntp5.*.com", "ntp6.*.com", "ntp7.*.com",
		// STUN / TURN / game console NAT traversal
		"+.stun.*.*", "+.stun.*.*.*", "+.stun.*.*.*.*", "+.stun.*.*.*.*.*",
		"+.turn.*.*", "+.turn.*.*.*",
		"+.nintendo.net", "+.playstation.net", "+.battlenet.com.cn",
		"+.wotgame.cn", "+.wggames.cn", "+.wowsgame.cn", "+.wargaming.net",
	}
	for _, d := range msDirectDomains {
		fakeIPFilter = append(fakeIPFilter, "+."+d)
	}
	for _, d := range appleDirectDomains {
		fakeIPFilter = append(fakeIPFilter, "+."+d)
	}
	for _, d := range steamAccelDomains {
		fakeIPFilter = append(fakeIPFilter, "+."+d)
	}

	nsPolicy := map[string]any{}
	domains := [][]string{steamAccelDomains, codexDNSDomains}
	if smart {
		// Only managed profiles define these providers. Keep #RULES so global
		// and direct modes can change live without pinning a proxy for DNS.
		nsPolicy["rule-set:Media,AI-Global,OpenAI,Claude,Gemini,GitHub,YouTube,Google"] = stableProxyDoH
		domains = append(domains, mediaCoreDomains, aiCoreDomains, exitCheckHosts)
	}
	for _, list := range domains {
		for _, d := range list {
			nsPolicy["+."+d] = stableProxyDoH
		}
	}
	nameservers := append([]string(nil), ipDirectDoHResolvers...)
	directNameservers := append([]string(nil), ipDirectDoHResolvers...)
	proxyServerNameservers := append([]string(nil), ipDirectDoHResolvers...)
	if systemFallback {
		// These bypass fake IP and can reach the main resolver before any direct dial.
		for _, suffix := range []string{"*", "+.lan", "+.local", "+.localhost", "+.localdomain", "+.home.arpa", "+.internal", "+.intranet", "+.corp", "+.arpa"} {
			nsPolicy[suffix] = []string{"system"}
		}
		directNameservers = append([]string{"system"}, directNameservers...)
		nameservers = append(nameservers, "system")
		proxyServerNameservers = append(proxyServerNameservers, "system")
	}
	if smart {
		// JSON emits China before Media. Resolve overlapping domestic domains
		// with the user's normal resolvers, just as before category routing.
		nsPolicy["rule-set:China"] = nameservers
	}
	cfg := map[string]any{
		"enable":                          true,
		"listen":                          fmt.Sprintf("127.0.0.1:%d", dnsPort),
		"ipv6":                            ipv6Enabled,
		"cache-algorithm":                 "arc",
		"prefer-h3":                       false,
		"enhanced-mode":                   "fake-ip",
		"fake-ip-range":                   "198.18.0.1/16",
		"fake-ip-filter":                  dedupeStrings(fakeIPFilter),
		"default-nameserver":              append([]string(nil), defaultBootstrapDNS...),
		"nameserver":                      nameservers,
		"nameserver-policy":               nsPolicy,
		"direct-nameserver":               directNameservers,
		"proxy-server-nameserver":         proxyServerNameservers,
		"direct-nameserver-follow-policy": false,
		"respect-rules":                   true,
	}
	if systemFallback {
		cfg["fallback"] = append([]string(nil), fallbackDoHResolvers...)
		cfg["fallback-filter"] = map[string]any{
			"geoip":  false,
			"ipcidr": []string{"240.0.0.0/4", "0.0.0.0/32"},
		}
	}
	return cfg
}

func buildSnifferConfig() map[string]any {
	return map[string]any{
		"enable":            true,
		"parse-pure-ip":     true,
		"force-dns-mapping": true,
		"sniff": map[string]any{
			"HTTP": map[string]any{"ports": []string{"80", "8080-8880"}, "override-destination": true},
			"TLS":  map[string]any{"ports": []string{"443", "8443"}},
			"QUIC": map[string]any{"ports": []string{"443", "8443"}},
		},
	}
}
