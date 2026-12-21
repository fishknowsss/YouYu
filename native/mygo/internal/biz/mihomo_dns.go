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
	codexDNSDomains = []string{"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com"}

	windowsIfaceRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _().#-]{0,126}$`)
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

func buildDNSConfig(dnsPort int) map[string]any {
	fakeIPFilter := []string{
		"*.lan", "*.local", "localhost.ptlogin2.qq.com",
		"dns.msftncsi.com", "www.msftconnecttest.com", "*.msftconnecttest.com", "*.msftncsi.com",
	}
	for _, d := range msDirectDomains {
		fakeIPFilter = append(fakeIPFilter, d, "*."+d)
	}
	for _, d := range steamAccelDomains {
		if strings.HasPrefix(d, "steamcloud-") || strings.HasPrefix(d, "steamcdn-") ||
			strings.HasPrefix(d, "steamstore-") || strings.HasPrefix(d, "steamuserimages-") {
			fakeIPFilter = append(fakeIPFilter, d)
		} else {
			fakeIPFilter = append(fakeIPFilter, "*."+d)
		}
	}
	fakeIPFilter = append(fakeIPFilter, "stun.*.*")

	nsPolicy := map[string]any{}
	for _, d := range append(append([]string(nil), steamAccelDomains...), codexDNSDomains...) {
		nsPolicy["+."+d] = append([]string(nil), stableProxyDoH...)
	}
	return map[string]any{
		"enable":                          true,
		"listen":                          fmt.Sprintf("127.0.0.1:%d", dnsPort),
		"ipv6":                            false,
		"cache-algorithm":                 "arc",
		"prefer-h3":                       false,
		"enhanced-mode":                   "fake-ip",
		"fake-ip-range":                   "198.18.0.1/16",
		"fake-ip-filter":                  dedupeStrings(fakeIPFilter),
		"default-nameserver":              append([]string(nil), defaultBootstrapDNS...),
		"nameserver":                      append([]string(nil), ipDirectDoHResolvers...),
		"nameserver-policy":               nsPolicy,
		"direct-nameserver":               append([]string(nil), ipDirectDoHResolvers...),
		"proxy-server-nameserver":         append([]string(nil), ipDirectDoHResolvers...),
		"direct-nameserver-follow-policy": false,
		"respect-rules":                   true,
	}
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
