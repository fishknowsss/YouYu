package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"golang.org/x/net/idna"
)

type subscriptionSource uint8

const (
	startupSubscription subscriptionSource = iota
	refreshSubscription
	currentSubscription
	cachedSubscription
	restoreSubscription
)

// A running core parses a candidate before applying it. Only an accepted
// response can advance the cache. Manual refresh never accepts a stale copy.
type configurationCandidate struct {
	config            []byte
	subscription      []byte
	cachePath         string
	sourceKey         string
	autoNode          string
	physicalInterface string
	ports             RuntimePorts
	hasProviders      bool
	managed           bool
	cached            bool
	fetched           bool
	userinfo          *SubscriptionUserinfo
	checked           *acceptedConfig
	retryInput        *MihomoConfigInput
}

type subscriptionAcceptedMeta struct {
	body         []byte
	hasProviders bool
	hash         string
	sourceKey    string
	userinfo     *SubscriptionUserinfo
	nodeCount    int
	fetched      bool
	at           time.Time
}

const subscriptionUserinfoCacheFile = "subscription-userinfo.json"

// Only accepted provider readings advance this interval. Local traffic may
// include direct connections and cannot account for other devices.
type quotaInterval struct {
	Start int64 `json:"start"`
	Last  int64 `json:"last"`
	Used  int64 `json:"used"`
}

type persistedUserinfoCache struct {
	Version   int                              `json:"version"`
	Entries   map[string]*SubscriptionUserinfo `json:"entries"`
	UpdatedAt map[string]string                `json:"updatedAt,omitempty"`
	Intervals map[string]quotaInterval         `json:"intervals,omitempty"`
}

// subscriptionUserinfoStore persists Subscription-Userinfo per source URL
// keyed by SHA-256 digest so raw subscription URLs/tokens are never written
// to a second file on disk (preserving cloud-config isolation as well).
type subscriptionUserinfoStore struct {
	mu        sync.Mutex
	filePath  string
	dirty     bool
	entries   map[string]*SubscriptionUserinfo
	updatedAt map[string]string
	intervals map[string]quotaInterval
}

func userinfoCacheKey(source string) string {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" || strings.HasPrefix(trimmed, "manual:") {
		return ""
	}
	sum := sha256.Sum256([]byte(trimmed))
	return hex.EncodeToString(sum[:])
}

func newSubscriptionUserinfoStore(dataDir string) *subscriptionUserinfoStore {
	s := &subscriptionUserinfoStore{
		filePath:  filepath.Join(dataDir, subscriptionUserinfoCacheFile),
		entries:   map[string]*SubscriptionUserinfo{},
		updatedAt: map[string]string{},
		intervals: map[string]quotaInterval{},
	}
	raw, err := regularFile(s.filePath, 256<<10)
	if err != nil {
		return s
	}
	var loaded persistedUserinfoCache
	if json.Unmarshal(raw, &loaded) != nil || loaded.Version != 1 || len(loaded.Entries) == 0 {
		return s
	}
	for k, v := range loaded.Entries {
		if k != "" && v != nil {
			s.entries[k] = cloneUserinfo(v)
			s.updatedAt[k] = loaded.UpdatedAt[k]
			if q, ok := loaded.Intervals[k]; ok {
				s.intervals[k] = q
			}
		}
	}
	return s
}

// On launch either file may be newer after a failed write. Older caches
// have no per-source timestamp, so use their last successful write time.
func (s *subscriptionUserinfoStore) restoreProfiles(profiles []SubscriptionProfile) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	legacyTime := ""
	if info, err := os.Lstat(s.filePath); err == nil {
		legacyTime = formatISOMillis(info.ModTime())
	}
	for _, p := range profiles {
		if p.Kind != "url" || p.Userinfo == nil {
			continue
		}
		key := userinfoCacheKey(p.URL)
		stamp := s.updatedAt[key]
		if stamp == "" {
			stamp = legacyTime
		}
		if s.entries[key] == nil || p.UpdatedAt > stamp {
			if !userinfoEqual(s.entries[key], p.Userinfo) {
				s.entries[key] = cloneUserinfo(p.Userinfo)
				delete(s.intervals, key)
				s.dirty = true
			}
			s.updatedAt[key] = p.UpdatedAt
		}
	}
	changed := false
	for i, p := range profiles {
		if p.Kind == "url" {
			key := userinfoCacheKey(p.URL)
			if info := s.entries[key]; info != nil && !userinfoEqual(info, p.Userinfo) {
				profiles[i].Userinfo = cloneUserinfo(info)
				profiles[i].UpdatedAt = max(p.UpdatedAt, s.updatedAt[key])
				changed = true
			}
		}
	}
	return changed
}

func (s *subscriptionUserinfoStore) Get(source string) *SubscriptionUserinfo {
	info, _ := s.snapshot(source)
	return info
}

func (s *subscriptionUserinfoStore) snapshot(source string) (*SubscriptionUserinfo, *SubscriptionPace) {
	if s == nil {
		return nil, nil
	}
	key := userinfoCacheKey(source)
	if key == "" {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	info := cloneUserinfo(s.entries[key])
	q := s.intervals[key]
	used, ok := quotaUsed(info)
	seconds := q.Last - q.Start
	if !ok || q.Start <= 0 || seconds < 86400 || q.Used < 0 || used < q.Used {
		return info, nil
	}
	return info, &SubscriptionPace{DailyBytes: float64(used-q.Used) * 86400 / float64(seconds), ElapsedSeconds: seconds, ObservedAt: q.Last}
}

func quotaUsed(info *SubscriptionUserinfo) (int64, bool) {
	if info == nil || info.Total == nil || *info.Total <= 0 || info.Expire == nil || *info.Expire <= 0 || (info.Upload == nil && info.Download == nil) {
		return 0, false
	}
	var used int64
	for _, n := range []*int64{info.Upload, info.Download} {
		if n != nil {
			if *n < 0 || *n > math.MaxInt64-used {
				return 0, false
			}
			used += *n
		}
	}
	return used, true
}

func (s *subscriptionUserinfoStore) observeQuota(key string, info *SubscriptionUserinfo, at int64) {
	used, ok := quotaUsed(info)
	if !ok {
		delete(s.intervals, key)
		return
	}
	prev := s.entries[key]
	_, valid := quotaUsed(prev)
	q := s.intervals[key]
	continuous := func(before, after *int64) bool {
		if before == nil || after == nil {
			return before == after
		}
		return *after >= *before
	}
	if !valid || q.Start <= 0 || at < q.Last || *info.Total != *prev.Total || *info.Expire != *prev.Expire ||
		!continuous(prev.Upload, info.Upload) || !continuous(prev.Download, info.Download) {
		q = quotaInterval{Start: at, Used: used}
	}
	q.Last = at
	if s.intervals[key] != q {
		s.intervals[key] = q
		s.dirty = true
	}
}

// Both files need the same, strictly increasing source timestamp even if
// two refreshes finish in one millisecond or the system clock moves back.
func (s *subscriptionUserinfoStore) Set(source string, info *SubscriptionUserinfo, at time.Time) (string, error) {
	key := userinfoCacheKey(source)
	if s == nil || key == "" {
		return formatISOMillis(at), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if info != nil {
		s.observeQuota(key, info, at.Unix())
	}
	if prev, err := time.Parse(isoMillisLayout, s.updatedAt[key]); err == nil && at.Sub(prev) < time.Millisecond {
		at = prev.Add(time.Millisecond)
	}
	stamp := formatISOMillis(at)
	if info != nil && !userinfoEqual(s.entries[key], info) {
		s.entries[key] = cloneUserinfo(info)
		s.dirty = true
	}
	if s.entries[key] != nil {
		s.updatedAt[key] = stamp
	}
	return stamp, s.flushLocked()
}

func (s *subscriptionUserinfoStore) RetainOnly(sources ...string) error {
	if s == nil {
		return nil
	}
	keep := make(map[string]bool, len(sources))
	for _, src := range sources {
		if key := userinfoCacheKey(src); key != "" {
			keep[key] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.entries {
		if !keep[k] {
			delete(s.entries, k)
			delete(s.updatedAt, k)
			delete(s.intervals, k)
			s.dirty = true
		}
	}
	return s.flushLocked()
}

func (s *subscriptionUserinfoStore) Flush() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushLocked()
}

func (s *subscriptionUserinfoStore) flushLocked() error {
	if !s.dirty {
		return nil
	}
	if err := s.persistLocked(); err != nil {
		return err
	}
	s.dirty = false
	return nil
}

func (s *subscriptionUserinfoStore) persistLocked() error {
	if len(s.entries) == 0 {
		if err := os.Remove(s.filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writeJSONAtomic(s.filePath, persistedUserinfoCache{
		Version:   1,
		Entries:   s.entries,
		UpdatedAt: s.updatedAt,
		Intervals: s.intervals,
	})
}

// Remember one accepted configuration, never a second subscription body.
// A match can skip parsing or a stopped -t run. It never authorizes a
// process launch. A live match also requires the same active config file.
type acceptedConfig struct {
	cachePath                   string
	binary                      os.FileInfo // non-nil only for a staged refresh while disconnected
	settings, content, rendered [sha256.Size]byte
	hasProviders, managed       bool
	nodeCount                   int
	policyEnd                   int    // byte count of the accepted JSON policy prefix
	etag                        string // scoped to the exact source and never written to disk
}

func (m *MihomoProcess) lastAcceptedConfig(info os.FileInfo, staging bool) *acceptedConfig {
	m.mu.Lock()
	rec := m.acceptedConfig
	m.mu.Unlock()
	if rec == nil || !staging {
		return rec
	}
	if info == nil || rec.binary == nil || !info.Mode().IsRegular() ||
		rec.binary.Size() != info.Size() || !rec.binary.ModTime().Equal(info.ModTime()) || !os.SameFile(rec.binary, info) {
		return nil
	}
	return rec
}

var (
	// Production binaries always enforce strict public-only SSRF blocking.
	// Isolated tests using loopback httptest servers may allow exact 127.0.0.1 / ::1 / localhost.
	allowLoopbackInTests           = testing.Testing()
	errBlockedSubscriptionAddress  = errors.New("订阅地址不允许访问本机或内网地址")
	errResolvedNonPublicAddress    = errors.New("订阅域名解析为非公网地址")
	errInvalidSubscriptionRedirect = errors.New("订阅重定向无效")
	subscriptionLookupNetIP        = func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, network, host)
	}

	prefixThisNet4   = netip.MustParsePrefix("0.0.0.0/8")
	prefixCGNAT4     = netip.MustParsePrefix("100.64.0.0/10")
	prefixBenchmark4 = netip.MustParsePrefix("198.18.0.0/15")
	prefixReserved4  = netip.MustParsePrefix("240.0.0.0/4")
	prefixV4Compat6  = netip.MustParsePrefix("::/96")
	prefixDiscard6   = netip.MustParsePrefix("100::/64")
	prefixSiteLocal6 = netip.MustParsePrefix("fec0::/10")
	prefixNAT64Well  = netip.MustParsePrefix("64:ff9b::/96")
	prefixNAT64Local = netip.MustParsePrefix("64:ff9b:1::/48")
	prefix6to4       = netip.MustParsePrefix("2002::/16")
)

func isNonPublicAddr(addr netip.Addr) bool {
	if !addr.IsValid() || addr.Zone() != "" {
		return true
	}
	unmapped := addr.Unmap()
	if unmapped.IsLoopback() || unmapped.IsPrivate() || unmapped.IsLinkLocalUnicast() ||
		unmapped.IsLinkLocalMulticast() || unmapped.IsInterfaceLocalMulticast() ||
		unmapped.IsMulticast() || unmapped.IsUnspecified() {
		return true
	}
	if unmapped.Is4() {
		return prefixThisNet4.Contains(unmapped) ||
			prefixCGNAT4.Contains(unmapped) ||
			prefixBenchmark4.Contains(unmapped) ||
			prefixReserved4.Contains(unmapped)
	}
	if prefixV4Compat6.Contains(unmapped) || prefixDiscard6.Contains(unmapped) ||
		prefixSiteLocal6.Contains(unmapped) || prefixNAT64Local.Contains(unmapped) {
		return true
	}
	if prefixNAT64Well.Contains(unmapped) {
		b := unmapped.As16()
		return isNonPublicAddr(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
	}
	if prefix6to4.Contains(unmapped) {
		b := unmapped.As16()
		return isNonPublicAddr(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}))
	}
	return false
}

func isExactLoopbackAddr(addr netip.Addr) bool {
	if !addr.IsValid() || addr.Zone() != "" || addr.Is4In6() {
		return false
	}
	return addr == netip.AddrFrom4([4]byte{127, 0, 0, 1}) || addr == netip.IPv6Loopback()
}

func isTestLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(h)
	return err == nil && isExactLoopbackAddr(addr)
}

func isAllowedSubscriptionAddr(addr netip.Addr, allowLoopback bool) bool {
	if !addr.IsValid() || addr.Zone() != "" {
		return false
	}
	if allowLoopback && isExactLoopbackAddr(addr) {
		return true
	}
	return !isNonPublicAddr(addr)
}

func isAllowedSubscriptionHostname(host string, allowLoopback bool) bool {
	h := strings.TrimSuffix(host, ".")
	if addr, err := netip.ParseAddr(h); err == nil {
		return isAllowedSubscriptionAddr(addr, allowLoopback)
	}
	h, err := idna.Lookup.ToASCII(host)
	h = strings.TrimSuffix(h, ".")
	if err != nil || len(h) > 253 || h == "" {
		return false
	}
	if h == "localhost" {
		return allowLoopback
	}
	if !strings.Contains(h, ".") || h == "home.arpa" {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".localdomain", ".internal", ".home.arpa", ".lan", ".home", ".intranet", ".corp", ".private"} {
		if strings.HasSuffix(h, suffix) {
			return false
		}
	}
	// Reject shortened, octal and hexadecimal spellings recognized as
	// addresses by WHATWG URL, including malformed numeric final labels.
	for part := range strings.SplitSeq(h, ".") {
		if len(part) == 0 || len(part) > 63 {
			return false
		}
	}
	last := h[strings.LastIndexByte(h, '.')+1:]
	if strings.HasPrefix(last, "0x") && strings.Trim(last[2:], "0123456789abcdef") == "" {
		return false
	}
	return strings.Trim(last, "0123456789") != ""
}

func isNonPublicOrLoopbackHost(host string) bool {
	return !isAllowedSubscriptionHostname(host, false)
}

func validateExternalURL(address string) error {
	return validateSubscriptionAddress(address, allowLoopbackInTests)
}

func validateSubscriptionAddress(address string, allowLoopback bool) error {
	address = strings.TrimSpace(address)
	if address == "" || len(address) > 8192 || strings.ContainsAny(address, "#\\") ||
		strings.IndexFunc(address, unicode.IsControl) >= 0 || strings.IndexFunc(address, unicode.IsSpace) >= 0 {
		return errors.New("请填写有效的 HTTPS 订阅地址")
	}
	_, raw, _ := strings.Cut(address, "://")
	if end := strings.IndexAny(raw, "/?"); end >= 0 {
		raw = raw[:end]
	}
	u, err := url.Parse(address)
	if err != nil || strings.Contains(raw, "%") || u.Hostname() == "" || u.User != nil || strings.HasSuffix(u.Host, ":") ||
		strings.HasPrefix(u.Host, "[") != strings.Contains(u.Hostname(), ":") {
		return errors.New("请填写有效的 HTTPS 订阅地址")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || len(port) > 5 || n == 0 {
			return errors.New("请填写有效的 HTTPS 订阅地址")
		}
	}
	if _, err = url.PathUnescape(u.RawQuery); err != nil {
		return errors.New("请填写有效的 HTTPS 订阅地址")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
		if !isAllowedSubscriptionHostname(u.Hostname(), allowLoopback) {
			return errBlockedSubscriptionAddress
		}
		return nil
	case "http":
		if allowLoopback && isTestLoopbackHost(u.Hostname()) {
			return nil
		}
		return errors.New("请填写有效的 HTTPS 订阅地址")
	default:
		return errors.New("请填写有效的 HTTPS 订阅地址")
	}
}

func validateLocalSubscriptionAddress(address string) error {
	if strings.IndexFunc(address, unicode.IsControl) >= 0 {
		return errors.New("请填写有效的 HTTP 或 HTTPS 订阅地址")
	}
	address = strings.TrimSpace(address)
	if address == "" || len(address) > 8192 || strings.ContainsAny(address, "#\\") ||
		strings.IndexFunc(address, unicode.IsSpace) >= 0 {
		return errors.New("请填写有效的 HTTP 或 HTTPS 订阅地址")
	}
	_, raw, _ := strings.Cut(address, "://")
	if end := strings.IndexAny(raw, "/?"); end >= 0 {
		raw = raw[:end]
	}
	u, err := url.Parse(address)
	if err != nil || strings.Contains(raw, "%") || u.Hostname() == "" || u.User != nil || strings.HasSuffix(u.Host, ":") ||
		strings.HasPrefix(u.Host, "[") != strings.Contains(u.Hostname(), ":") {
		return errors.New("请填写有效的 HTTP 或 HTTPS 订阅地址")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || len(port) > 5 || n == 0 {
			return errors.New("请填写有效的 HTTP 或 HTTPS 订阅地址")
		}
	}
	if _, err = url.PathUnescape(u.RawQuery); err != nil {
		return errors.New("请填写有效的 HTTP 或 HTTPS 订阅地址")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("请填写有效的 HTTP 或 HTTPS 订阅地址")
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("订阅地址主机无效")
		}
		return nil
	}
	asciiHost, err := idna.Lookup.ToASCII(host)
	asciiHost = strings.TrimSuffix(asciiHost, ".")
	if err != nil || asciiHost == "" || len(asciiHost) > 253 {
		return errors.New("订阅地址主机无效")
	}
	for part := range strings.SplitSeq(asciiHost, ".") {
		if len(part) == 0 || len(part) > 63 {
			return errors.New("订阅地址主机无效")
		}
	}
	return nil
}

func localSubscriptionRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("订阅重定向过多")
	}
	if len(via) > 0 {
		orig := via[0].URL
		if strings.EqualFold(orig.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
			return errInvalidSubscriptionRedirect
		}
	}
	if err := validateLocalSubscriptionAddress(req.URL.String()); err != nil {
		return errInvalidSubscriptionRedirect
	}
	req.Header.Del("Referer")
	req.Header.Del("If-None-Match")
	req.Header.Del("Authorization")
	req.Header.Del("Cookie")
	req.Header.Del("Proxy-Authorization")
	return nil
}

func safeSubscriptionDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return dialSubscription(ctx, network, addr, false)
}

func dialSubscription(ctx context.Context, network, addr string, resolveVirtual bool) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, errors.New("订阅地址无效")
	}
	allowLoopback := allowLoopbackInTests

	if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		if !isAllowedSubscriptionAddr(ip, allowLoopback) {
			return nil, errBlockedSubscriptionAddress
		}
		return subscriptionDialIP(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
	}
	if !isAllowedSubscriptionHostname(host, allowLoopback) {
		return nil, errBlockedSubscriptionAddress
	}

	ipNet := "ip"
	switch network {
	case "tcp4", "udp4":
		ipNet = "ip4"
	case "tcp6", "udp6":
		ipNet = "ip6"
	}
	addrs, err := subscriptionLookupNetIP(ctx, ipNet, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, &net.DNSError{Err: "no addresses", IsNotFound: true}
	}
	allowed := make([]netip.Addr, 0, len(addrs))
	for _, a := range addrs {
		if a.Zone() == "" && prefixBenchmark4.Contains(a.Unmap()) {
			continue
		}
		if !isAllowedSubscriptionAddr(a, allowLoopback) {
			return nil, errResolvedNonPublicAddress
		}
		allowed = append(allowed, a.Unmap())
	}
	// Keep the original URL, TLS server name and Host. Never dial the virtual address.
	if len(allowed) == 0 {
		if !resolveVirtual {
			return nil, errResolvedFakeIP
		}
		allowed, err = lookupSubscriptionPublicIPs(ctx, ipNet, host)
		if err != nil {
			return nil, err
		}
	}
	var lastErr error
	for _, ip := range allowed {
		conn, dialErr := subscriptionDialIP(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, lastErr
}

func subscriptionRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("订阅重定向过多")
	}
	if len(via) > 0 {
		orig := via[0].URL
		if strings.EqualFold(orig.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
			return errInvalidSubscriptionRedirect
		}
		if !isTestLoopbackHost(orig.Hostname()) && isNonPublicOrLoopbackHost(req.URL.Hostname()) {
			return errInvalidSubscriptionRedirect
		}
	}
	raw := req.URL.String()
	if err := validateSubscription(&raw); err != nil {
		if errors.Is(err, errBlockedSubscriptionAddress) {
			return errBlockedSubscriptionAddress
		}
		return errInvalidSubscriptionRedirect
	}
	req.Header.Del("Referer")
	req.Header.Del("If-None-Match")
	req.Header.Del("Authorization")
	req.Header.Del("Cookie")
	req.Header.Del("Proxy-Authorization")
	return nil
}

type subscriptionResponse struct {
	body      []byte
	etag      string
	unchanged bool
	userinfo  *SubscriptionUserinfo
	verified  *acceptedConfig // conditional GET used this exact cache entry
}

func parseSubscriptionUserinfo(header string) *SubscriptionUserinfo {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return nil
	}
	var info SubscriptionUserinfo
	found := false
	for part := range strings.SplitSeq(trimmed, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		valStr := strings.TrimSpace(v)
		if valStr == "" {
			continue
		}
		var n int64
		if parsed, err := strconv.ParseInt(valStr, 10, 64); err == nil {
			n = parsed
		} else if f, err := strconv.ParseFloat(valStr, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 && f <= float64(math.MaxInt64) {
			n = int64(math.Round(f))
		} else {
			continue
		}
		if n < 0 {
			continue
		}
		val := n
		switch key {
		case "upload":
			info.Upload = &val
			found = true
		case "download":
			info.Download = &val
			found = true
		case "total":
			info.Total = &val
			found = true
		case "expire":
			info.Expire = &val
			found = true
		}
	}
	if !found {
		return nil
	}
	return &info
}

func subscriptionTag(resp *http.Response, fallback string) string {
	if resp.Request.Response != nil || strings.Contains(strings.ToLower(resp.Header.Get("Cache-Control")), "no-store") || resp.Header.Get("Vary") == "*" {
		return ""
	}
	// Only a single strong tag can stand for a previously accepted body.
	tag := resp.Header.Get("ETag")
	if tag == "" {
		return fallback
	}
	if len(tag) < 2 || len(tag) > 512 || tag[0] != '"' || tag[len(tag)-1] != '"' || strings.ContainsAny(tag[1:len(tag)-1], "\" \t\r\n") {
		return ""
	}
	return tag
}

const (
	subscriptionTotalBudget       = 12 * time.Second
	subscriptionDirectSplitBudget = 6 * time.Second
)

type subscriptionProxy func(*http.Request) (*url.URL, error)

func fixedProxy(raw string) subscriptionProxy {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil
	}
	return http.ProxyURL(u)
}

func subscriptionFallback(ctx context.Context, platform PlatformAdapter, local string, allowLocal bool) subscriptionProxy {
	if local != "" {
		return fixedProxy(local)
	}
	if resolver, ok := platform.(interface{ subscriptionPAC() subscriptionProxy }); ok && !allowLocal {
		if pac := resolver.subscriptionPAC(); pac != nil {
			return pac
		}
	}
	if reader, ok := platform.(systemProxyReader); ok {
		address, _ := reader.SystemProxyURL(ctx)
		return fixedProxy(address)
	}
	return nil
}

// Only send a conditional request while the exact bytes we accepted are
// still available. Retain them for this request only, including across a
// concurrent mode change which requires rendering the same bytes again.
func fetchSubscription(ctx context.Context, address string, receipt *acceptedConfig, proxyURL string) (*subscriptionResponse, error) {
	return fetchSubscriptionWithPolicy(ctx, address, receipt, fixedProxy(proxyURL), false)
}

func fetchSubscriptionWithPolicy(ctx context.Context, address string, receipt *acceptedConfig, proxyURL subscriptionProxy, allowLocal bool) (*subscriptionResponse, error) {
	if allowLocal {
		if err := validateLocalSubscriptionAddress(address); err != nil {
			return nil, err
		}
	} else if err := validateExternalURL(address); err != nil {
		return nil, err
	}
	if receipt == nil || receipt.etag == "" {
		return downloadSubscriptionWithPolicy(ctx, address, "", proxyURL, allowLocal)
	}
	saved, err := regularFile(receipt.cachePath, maxSubscriptionBody)
	if err != nil || sha256.Sum256(saved) != receipt.content {
		return downloadSubscriptionWithPolicy(ctx, address, "", proxyURL, allowLocal)
	}
	response, err := downloadSubscriptionWithPolicy(ctx, address, receipt.etag, proxyURL, allowLocal)
	if err != nil {
		return nil, err
	}
	response.verified = receipt
	if response.unchanged {
		response.body = saved
	}
	return response, nil
}

func validateFallbackProxyTarget(u *url.URL) error {
	if u == nil || u.Hostname() == "" || u.User != nil {
		return errors.New("订阅地址无效")
	}
	if !isAllowedSubscriptionHostname(u.Hostname(), allowLoopbackInTests) {
		return errBlockedSubscriptionAddress
	}
	if !allowLoopbackInTests && !strings.EqualFold(u.Scheme, "https") {
		return errBlockedSubscriptionAddress
	}
	return nil
}

// The advertised size is only an allocation hint. Chunked or decompressed
// bodies must pass the same limit, including the overflow byte.
func readProviderBody(resp *http.Response, limit int64) ([]byte, error) {
	var buf bytes.Buffer
	buf.Grow(int(min(max(16<<10, resp.ContentLength), 1<<20, limit)) + bytes.MinRead)
	_, err := buf.ReadFrom(io.LimitReader(resp.Body, limit+1))
	return buf.Bytes(), err
}

func downloadSubscription(ctx context.Context, address, tag, proxyURL string) (*subscriptionResponse, error) {
	return downloadSubscriptionWithPolicy(ctx, address, tag, fixedProxy(proxyURL), false)
}

func downloadSubscriptionWithPolicy(ctx context.Context, address, tag string, fallbackProxy subscriptionProxy, allowLocal bool) (*subscriptionResponse, error) {
	parsedAddr, parseErr := url.Parse(strings.TrimSpace(address))
	if parseErr != nil || parsedAddr.Hostname() == "" || parsedAddr.User != nil {
		return nil, errors.New("订阅地址无效")
	}
	if allowLocal {
		if err := validateLocalSubscriptionAddress(address); err != nil {
			return nil, err
		}
	} else if !isAllowedSubscriptionHostname(parsedAddr.Hostname(), allowLoopbackInTests) {
		return nil, errBlockedSubscriptionAddress
	}

	totalCtx, cancelTotal := context.WithTimeout(ctx, subscriptionTotalBudget)
	defer cancelTotal()

	doFetch := func(attemptCtx context.Context, proxy func(*http.Request) (*url.URL, error), resolveVirtual bool) (*subscriptionResponse, error) {
		transport := newHTTPTransport(proxy)
		if proxy == nil && !allowLocal {
			transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				// net/http can detach dial cancellation from the request.
				dialCtx, cancel := context.WithCancel(ctx)
				stop := context.AfterFunc(attemptCtx, cancel)
				defer stop()
				defer cancel()
				return dialSubscription(dialCtx, network, addr, resolveVirtual)
			}
		}
		defer transport.CloseIdleConnections()
		checkRedirect := subscriptionRedirect
		if allowLocal {
			checkRedirect = localSubscriptionRedirect
		}
		client := &http.Client{Transport: transport, CheckRedirect: checkRedirect}
		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, address, nil)
		if err != nil {
			return nil, errors.New("订阅地址无效")
		}
		req.Header.Set("User-Agent", mihomoUserAgent)
		if tag != "" {
			req.Header.Set("If-None-Match", tag)
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// url.Error can contain the subscription secret.
			for _, reason := range []error{errVirtualDNSUnavailable, errResolvedFakeIP, errResolvedNonPublicAddress, errBlockedSubscriptionAddress, errInvalidSubscriptionRedirect} {
				if errors.Is(err, reason) {
					return nil, reason
				}
			}
			var network net.Error
			var dns *net.DNSError
			var certificate *tls.CertificateVerificationError
			switch {
			case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &network) && network.Timeout():
				return nil, subscriptionConnectionFailure("订阅服务连接超时")
			case errors.As(err, &dns):
				return nil, subscriptionConnectionFailure("订阅域名解析失败")
			case errors.As(err, &certificate):
				return nil, subscriptionConnectionFailure("订阅服务证书校验失败")
			}
			return nil, errSubscriptionConnect
		}
		defer resp.Body.Close()
		userinfo := parseSubscriptionUserinfo(resp.Header.Get("Subscription-Userinfo"))
		if resp.StatusCode == http.StatusNotModified && tag != "" && resp.Request.Response == nil {
			return &subscriptionResponse{unchanged: true, etag: subscriptionTag(resp, tag), userinfo: userinfo}, nil
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("获取订阅失败（HTTP %d）", resp.StatusCode)
		}
		body, err := readProviderBody(resp, maxSubscriptionBody)
		if err != nil {
			return nil, errors.New("读取订阅失败")
		}
		if len(body) > maxSubscriptionBody {
			return nil, errors.New("订阅内容过大")
		}
		return &subscriptionResponse{body: body, etag: subscriptionTag(resp, ""), userinfo: userinfo}, nil
	}

	if allowLocal && !isAllowedSubscriptionHostname(parsedAddr.Hostname(), false) {
		fallbackProxy = nil
	}

	directCtx := totalCtx
	var cancelDirect context.CancelFunc
	if fallbackProxy != nil {
		directCtx, cancelDirect = context.WithTimeout(totalCtx, subscriptionDirectSplitBudget)
		defer cancelDirect()
	}

	canResolveVirtual := !allowLocal && parsedAddr.Scheme == "https"
	response, err := doFetch(directCtx, nil, canResolveVirtual && fallbackProxy == nil)
	if err == nil || errors.Is(err, errBlockedSubscriptionAddress) || errors.Is(err, errInvalidSubscriptionRedirect) || fallbackProxy == nil || totalCtx.Err() != nil {
		return response, subscriptionFetchError(ctx, err)
	}
	if !allowLocal {
		if policyErr := validateFallbackProxyTarget(parsedAddr); policyErr != nil {
			return nil, policyErr
		}
	}
	// Prefer a working local tunnel. A nonresponsive proxy must leave time
	// for independent resolution, without extending the overall deadline.
	proxyCtx := totalCtx
	if errors.Is(err, errResolvedFakeIP) {
		var cancel context.CancelFunc
		proxyCtx, cancel = context.WithTimeout(totalCtx, 4*time.Second)
		defer cancel()
	}
	fallback, fallbackErr := doFetch(proxyCtx, fallbackProxy, false)
	if fallbackErr == nil || errors.Is(fallbackErr, errBlockedSubscriptionAddress) || errors.Is(fallbackErr, errInvalidSubscriptionRedirect) ||
		(errors.Is(err, errResolvedNonPublicAddress) && !errors.Is(fallbackErr, errSubscriptionConnect)) {
		return fallback, subscriptionFetchError(ctx, fallbackErr)
	}
	if canResolveVirtual && errors.Is(err, errResolvedFakeIP) && totalCtx.Err() == nil {
		response, err = doFetch(totalCtx, nil, true)
	}
	return response, subscriptionFetchError(ctx, err)
}

func (m *MihomoProcess) prepareConfiguration(ctx context.Context, st AppSettings, ports RuntimePorts, source subscriptionSource, previous []byte, response *subscriptionResponse) (*configurationCandidate, error) {
	return m.prepareConfigurationWithAllocator(ctx, st, ports, nil, source, previous, response)
}

func (m *MihomoProcess) prepareConfigurationWithAllocator(ctx context.Context, st AppSettings, ports RuntimePorts, allocatePorts func() (RuntimePorts, error), source subscriptionSource, previous []byte, response *subscriptionResponse) (*configurationCandidate, error) {
	manualLinks := st.ManualNodeLinks()
	localYAMLID := st.LocalYAMLID()
	isManual := manualLinks != ""
	isLocalYAML := localYAMLID != ""
	allowLocal := st.ActiveAllowLocal()
	address := strings.TrimSpace(st.SubscriptionURL)
	sourceKey := st.EffectiveSourceKey()
	if !isManual && !isLocalYAML {
		if address == "" {
			return nil, errors.New("请先配置订阅地址")
		}
		if allowLocal {
			if err := validateLocalSubscriptionAddress(address); err != nil {
				return nil, err
			}
		} else if err := validateSubscription(&address); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var binary os.FileInfo
	staging := ports.ControllerPort == 0 && allocatePorts == nil
	if staging {
		binary, _ = os.Lstat(m.binaryPath)
	}
	receipt := m.lastAcceptedConfig(binary, staging)
	if previous == nil && (!staging || receipt == nil) {
		if err := m.verifyBinary(); err != nil {
			return nil, err
		}
	}
	work := m.workDir()
	if err := os.MkdirAll(work, 0700); err != nil {
		return nil, err
	}
	iface := ""
	var err error
	if st.TUNEnabled {
		iface, err = m.readPhysicalUplink(ctx)
		if err != nil {
			return nil, err
		}
	}
	m.mu.Lock()
	logLevel := m.logLevel
	m.mu.Unlock()
	cache := filepath.Join(work, subscriptionCacheName(sourceKey))
	profile := st.ActiveSubscription()
	pinned := profile != nil && profile.Kind == "url" && profile.ContentHash != "" && source != refreshSubscription
	if isLocalYAML || pinned {
		cache = subscriptionSourcePath(m.userDataDir, *profile)
	}
	base := MihomoConfigInput{
		UsageOwner:      st.ActiveSubscriptionID,
		SubscriptionURL: sourceKey, Secret: st.ControllerSecret, Mode: st.Mode, LogLevel: logLevel, RuleProfile: st.RuleProfile,
		AdBlockEnabled: st.AdBlockEnabled, DNSEnhanced: st.DNSEnhanced, DNSSystemFallback: st.DNSSystemFallback,
		SnifferEnabled: st.SnifferEnabled, IPv6Enabled: st.IPv6Enabled, TUNEnabled: st.TUNEnabled, AllowLan: st.AllowLan,
		UserRules: st.UserRules, Ports: ports, PhysicalInterface: iface,
	}
	if st.automaticFavorites() {
		if len(st.FavoriteNodes) == 0 && !staging {
			return nil, errNoFavorite
		}
		base.FavoriteNodes = st.FavoriteNodes
	}
	// The automatic favorite allowlist is part of the rendered policy.
	// A selected leaf, mode and log level are still controller state.
	key := base
	key.Mode, key.LogLevel, key.Ports = "", "", RuntimePorts{}
	params, err := json.Marshal(key)
	if err != nil {
		return nil, err
	}
	fingerprint := sha256.Sum256(params)
	samePolicy := receipt != nil && receipt.cachePath == cache && receipt.settings == fingerprint
	matching := samePolicy && (staging || previous != nil && receipt.rendered == sha256.Sum256(previous))
	resolveSystemProxyURL := func() string {
		if reader, ok := m.platform.(systemProxyReader); ok {
			p, _ := reader.SystemProxyURL(ctx)
			return p
		}
		return ""
	}
	resolveFallbackProxyURL := func() string {
		if local := m.localProxyURL(); local != "" {
			return local
		}
		return resolveSystemProxyURL()
	}
	build := func(data []byte, cached bool) (*configurationCandidate, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		check := &acceptedConfig{cachePath: cache, binary: binary, settings: fingerprint, content: sha256.Sum256(data)}
		if cached && !isManual && receipt != nil && receipt.cachePath == cache {
			if receipt.content != check.content {
				return nil, errors.New("订阅缓存已变化，请重新刷新")
			}
			check.etag = receipt.etag
		}
		candidate := &configurationCandidate{
			subscription: data, cachePath: cache, sourceKey: sourceKey, ports: ports,
			cached: cached, fetched: !cached, physicalInterface: iface, checked: check,
		}
		if previous == nil && !staging && cached && samePolicy && receipt.policyEnd > 0 {
			var fallbackNames map[string]bool
			if base.RuleProfile == "ruleset" {
				fallbackNames = m.prefetchMissingRulesets(ctx, resolveFallbackProxyURL(), base.AdBlockEnabled)
			}
			if len(fallbackNames) == 0 {
				file, e := regularFile(filepath.Join(work, "config.yaml"), maxSubscriptionBody)
				if e == nil && sha256.Sum256(file) == receipt.rendered {
					renderBase := base
					if allocatePorts != nil {
						allocated, allocErr := allocatePorts()
						if allocErr != nil {
							return nil, allocErr
						}
						renderBase.Ports = allocated
						candidate.ports = allocated
					}
					config, err := appendRuntimeOptions(file[:receipt.policyEnd], renderBase)
					if err != nil {
						return nil, err
					}
					*check = *receipt
					check.rendered = sha256.Sum256(config)
					candidate.config = config
					candidate.hasProviders, candidate.managed = receipt.hasProviders, receipt.managed
					return candidate, nil
				}
			}
		}
		if matching && receipt.content == check.content {
			*check = *receipt
			candidate.config = previous
			candidate.hasProviders = receipt.hasProviders
			if response != nil && response.verified == receipt {
				candidate.cached = true
			} else if !cached {
				saved, e := regularFile(cache, maxSubscriptionBody)
				candidate.cached = e == nil && bytes.Equal(saved, data)
			}
			return candidate, nil
		}
		if staging && receipt != nil {
			if err := m.verifyBinary(); err != nil {
				return nil, err
			}
		}
		renderInput := base
		if err := m.renderCandidate(ctx, renderInput, candidate, previous, source, resolveFallbackProxyURL, allocatePorts); err != nil {
			return nil, err
		}
		return candidate, nil
	}
	if isManual {
		normalized, _, normErr := NormalizeNodeLinks(manualLinks)
		if normErr != nil {
			return nil, normErr
		}
		return build([]byte(normalized), true)
	}
	if source == cachedSubscription || source == restoreSubscription {
		return build(response.body, true)
	}
	if isLocalYAML {
		saved, readErr := readSubscriptionYAML(m.userDataDir, *profile)
		if readErr != nil {
			return nil, readErr
		}
		return build(saved, true)
	}
	if pinned {
		saved, err := regularFile(cache, maxSubscriptionBody)
		if err != nil || subscriptionDigest(saved) != profile.ContentHash {
			return nil, errors.New("已恢复的订阅版本缺失，请重新刷新")
		}
		return build(saved, true)
	}
	if source == startupSubscription && m.subscriptionFresh(cache, st.SubscriptionRefreshIntervalHours) {
		if saved, e := regularFile(cache, maxSubscriptionBody); e == nil {
			if c, e := build(saved, true); e == nil {
				return c, nil
			}
		}
	}
	if source == currentSubscription {
		saved, readErr := regularFile(cache, maxSubscriptionBody)
		if readErr != nil {
			return nil, errors.New("无法读取当前订阅，请先刷新")
		}
		return build(saved, true)
	}
	if response == nil {
		var conditional *acceptedConfig
		if source == refreshSubscription && matching {
			conditional = receipt
		}
		response, err = fetchSubscriptionWithPolicy(ctx, address, conditional, subscriptionFallback(ctx, m.platform, m.localProxyURL(), allowLocal), allowLocal)
	}
	var data []byte
	if err == nil {
		if response.unchanged && matching && response.verified == receipt {
			check := *receipt
			check.etag = response.etag
			return &configurationCandidate{
				config: previous, subscription: response.body, cachePath: cache, sourceKey: sourceKey,
				physicalInterface: iface, cached: true, fetched: true, userinfo: cloneUserinfo(response.userinfo),
				checked: &check, hasProviders: receipt.hasProviders,
			}, nil
		}
		data = response.body
		var candidate *configurationCandidate
		candidate, err = build(data, response.unchanged)
		if err == nil {
			candidate.fetched = true
			candidate.userinfo = cloneUserinfo(response.userinfo)
			candidate.checked.etag = response.etag
			return candidate, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if source != startupSubscription {
		return nil, err
	}
	if saved, readErr := regularFile(cache, maxSubscriptionBody); readErr == nil && !bytes.Equal(saved, data) {
		if prev, validationErr := build(saved, true); validationErr == nil {
			if m.logLine != nil {
				m.logLine("当前订阅不可用，已加载上次验证通过的订阅")
			}
			return prev, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, err
}

func subscriptionCacheName(address string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(address)))
	return "subscription-cache-" + hex.EncodeToString(sum[:]) + ".yaml"
}

// Render only when the accepted input changed. Running cores parse live
// replacements. At startup the real core parses stdin before OS takeover.
func (m *MihomoProcess) renderCandidate(ctx context.Context, input MihomoConfigInput, c *configurationCandidate, previous []byte, source subscriptionSource, resolveProxyURL func() string, allocatePorts func() (RuntimePorts, error)) error {
	staging := input.Ports.ControllerPort == 0 && allocatePorts == nil
	parsed := parseSubscription(c.subscription)
	if parsed == nil {
		_, count, err := NormalizeNodeLinks(string(c.subscription))
		if err != nil || count == 0 {
			return errors.New("订阅内容无效")
		}
		c.checked.nodeCount = count
		input.ProviderFile = "provider-" + hex.EncodeToString(c.checked.content[:]) + ".txt"
	} else {
		c.checked.nodeCount = countParsedNodes(parsed)
	}
	if input.RuleProfile == "ruleset" && !staging {
		proxyURL := ""
		if resolveProxyURL != nil {
			proxyURL = resolveProxyURL()
		}
		input.RuleFallbackNames = m.prefetchMissingRulesets(ctx, proxyURL, input.AdBlockEnabled)
	}
	if allocatePorts != nil {
		var err error
		if input.Ports, err = allocatePorts(); err != nil {
			return err
		}
	} else if staging {
		var err error
		if input.Ports, err = AllocateDistinctRuntimePorts(); err != nil {
			return err
		}
	}
	c.ports = input.Ports
	config, policyEnd, err := renderConfig(input, parsed)
	if err != nil {
		return err
	}
	providers, _ := parsed["proxy-providers"].(map[string]any)
	c.config = config
	c.hasProviders = input.ProviderFile != "" || len(providers) > 0
	c.managed = parsed["proxy-groups"] == nil && parsed["rules"] == nil
	c.checked.hasProviders, c.checked.managed = c.hasProviders, c.managed
	if input.RuleProfile == "ruleset" && (!c.managed || c.hasProviders) && bytes.Contains(config, []byte(aiFallbackGroupName)) {
		c.retryInput = &input
	}
	if staging {
		err = m.validateConfiguration(ctx, c, input.ProviderFile)
		if errors.Is(err, errRejectedConfig) && ctx.Err() == nil && c.removeAIBackup() {
			err = m.validateConfiguration(ctx, c, input.ProviderFile)
			if err == nil {
				m.logAIBackupDisabled()
			}
		}
		return err
	}
	c.checked.rendered = sha256.Sum256(config)
	if input.ProviderFile == "" {
		c.checked.policyEnd = policyEnd
	}
	unchanged := bytes.Equal(previous, config)
	if !c.cached && (unchanged || source == startupSubscription) {
		saved, e := regularFile(c.cachePath, maxSubscriptionBody)
		c.cached = e == nil && bytes.Equal(saved, c.subscription)
	}
	if input.ProviderFile != "" && !unchanged {
		return writeFileAtomic(filepath.Join(m.workDir(), input.ProviderFile), c.subscription)
	}
	return nil
}

// Retry only the optional group after a definite parse refusal. Always render
// from the original bytes so provider paths, names and user rules survive.
func (c *configurationCandidate) removeAIBackup() bool {
	if c.retryInput == nil {
		return false
	}
	in := *c.retryInput
	c.retryInput = nil
	in.withoutAIBackup = true
	config, _, err := renderConfig(in, parseSubscription(c.subscription))
	if err != nil || bytes.Equal(config, c.config) {
		return false
	}
	c.config = config
	c.checked.rendered = sha256.Sum256(config)
	c.checked.policyEnd = 0
	return true
}

func (m *MihomoProcess) logAIBackupDisabled() {
	if m.logLine != nil {
		m.logLine("AI 备用组不可用，已按现有节点重新匹配出口")
	}
}

func (m *MihomoProcess) validateConfiguration(ctx context.Context, c *configurationCandidate, provider string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(m.workDir(), ".validation-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if provider != "" {
		if err = os.WriteFile(filepath.Join(dir, provider), c.subscription, 0600); err != nil {
			return err
		}
	}
	timeout, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, m.binaryPath, "-t", "-d", dir, "-f", "-")
	cmd.Stdin = bytes.NewReader(c.config)
	cmd.Env = m.mihomoEnv()
	// Validation output may contain raw credentials. Never expose it to logs.
	cleanup, err := m.startCoreProcess(cmd)
	if err == nil {
		err = cmd.Wait()
		cleanup()
	}
	if timeout.Err() != nil {
		return timeout.Err()
	}
	if err != nil {
		return errRejectedConfig
	}
	return nil
}

// Remember successful fetches only for this process, keyed by the exact
// source. Restarting the app or explicitly refreshing always checks the server.
func (m *MihomoProcess) subscriptionAge(cache string) (time.Duration, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastFetchPath != cache || m.lastFetchedAt.IsZero() {
		return 0, false
	}
	return time.Since(m.lastFetchedAt), true
}

func (m *MihomoProcess) subscriptionFresh(cache string, hours int) bool {
	age, ok := m.subscriptionAge(cache)
	return ok && (hours == 0 || age < time.Duration(hours)*time.Hour)
}

func (m *MihomoProcess) untilRefresh(hours int) time.Duration {
	interval := time.Duration(hours) * time.Hour
	if age, ok := m.subscriptionAge(filepath.Join(m.workDir(), subscriptionCacheName(m.LoadedSubscriptionURL()))); ok && age < interval {
		return interval - age
	}
	return interval
}

// Persist the original subscription and settings as one logical change.
// A rejected settings/cloud commit must not leave an uncommitted cache.
func (m *MihomoProcess) acceptSubscription(c *configurationCandidate, commit func() error) error {
	var before []byte
	if !c.cached && commit != nil {
		var err error
		before, err = regularFile(c.cachePath, maxSubscriptionBody)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && bytes.Equal(before, c.subscription) {
			c.cached = true
		}
	}
	if !c.cached {
		if err := writeFileAtomic(c.cachePath, c.subscription); err != nil {
			return err
		}
	}
	if commit != nil {
		if err := commit(); err != nil {
			if c.cached {
				return err
			}
			if before != nil {
				return errors.Join(err, writeFileAtomic(c.cachePath, before))
			}
			return errors.Join(err, os.Remove(c.cachePath))
		}
	}
	m.mu.Lock()
	m.acceptedConfig = c.checked
	if c.fetched {
		m.lastFetchPath, m.lastFetchedAt = c.cachePath, time.Now()
	}
	if c.checked != nil && len(c.subscription) > 0 {
		m.lastAcceptedMeta = &subscriptionAcceptedMeta{
			sourceKey: c.sourceKey,
			body:      c.subscription, hash: hex.EncodeToString(c.checked.content[:]), hasProviders: c.hasProviders,
			userinfo:  cloneUserinfo(c.userinfo),
			nodeCount: c.checked.nodeCount,
			fetched:   c.fetched,
			at:        time.Now(),
		}
	}
	m.mu.Unlock()
	return nil
}

// An unpinned URLTest winner may change on its own. Only carry a
// controller choice across a local policy edit, never persist it as manual.
func automaticChoiceForReload(groups map[string]mihomoProxyItem) string {
	root, _, _ := findSelector(groups)
	node := followSelection(root, len(groups), func(name string) (string, bool) {
		item, ok := groups[name]
		if item.automatic() && item.Fixed != item.Now {
			return "", true
		}
		return item.Now, ok
	})
	return usageLeaf(node)
}

// Reconfiguring while stopped validates and stages the exact bytes without acquiring
// the system proxy. A running core consumes a validated payload in place so
// the mixed port and OS proxy ownership survive an update.
func (m *MihomoProcess) reload(ctx context.Context, st AppSettings, source subscriptionSource, commit func() error, response *subscriptionResponse) error {
	m.mu.Lock()
	ports, liveMode := m.ports, m.liveMode
	accepted, profile := m.acceptedConfig, m.loadedProfileID
	m.mu.Unlock()
	live := ports.ControllerPort != 0
	if !live && source != restoreSubscription && (commit != nil || source != refreshSubscription) {
		return errors.New("代理内核已退出")
	}
	file := filepath.Join(m.workDir(), "config.yaml")
	var previous []byte
	var err error
	if live {
		previous, err = os.ReadFile(file)
		if err != nil || len(previous) == 0 {
			return errors.New("无法保留当前配置")
		}
	}
	candidate, err := m.prepareConfiguration(ctx, st, ports, source, previous, response)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if !live {
		return m.acceptSubscription(candidate, commit)
	}
	activateFavorites := st.automaticFavorites() && source == currentSubscription && commit != nil
	if !activateFavorites && bytes.Equal(previous, candidate.config) && !m.profileChanged(st.ActiveSubscriptionID) {
		// Refresh external provider lists even if the outer YAML is unchanged.
		if source == refreshSubscription && candidate.hasProviders {
			// The next catalog read checks the provider version, including partial updates.
			err = m.UpdateProviders(ctx)
			// Provider PUTs can partially succeed or outlive cancellation.
			// They have no controller rollback. Verify the live selector even on failure.
			if st.automaticFavorites() {
				verify, done := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
				_, _, routeErr := m.restoreFavorite(verify, st, false, nil, nil)
				done()
				if routeErr != nil {
					m.uncertainConfig = true
					return errors.Join(err, routeErr)
				}
			}
			if err != nil {
				return err
			}
		}
		// Mode may have changed through PATCH since config.yaml was saved.
		modeChanged := liveMode != st.Mode
		if modeChanged {
			m.beginSwitch(false)
			defer m.endSwitch()
			if err = m.SetMode(ctx, st.Mode); err != nil {
				return err
			}
		}
		if err = m.acceptSubscription(candidate, commit); err != nil {
			if modeChanged {
				revert, done := context.WithTimeout(context.Background(), 3*time.Second)
				defer done()
				err = errors.Join(err, m.SetMode(revert, liveMode))
			}
			return err
		}
		m.mu.Lock()
		nextSource := st.EffectiveSourceKey()
		sourceChanged := m.loadedSubURL != nextSource
		m.loadedSubURL = nextSource
		m.loadedProfileID = st.ActiveSubscriptionID
		m.mu.Unlock()
		if sourceChanged {
			m.resetNodes()
		}
		return nil
	}
	// Only a different payload needs a rollback image. Selection and mode
	// can both have changed in memory since the previous config was loaded.
	priorGroups, err := m.selectedGroups(ctx, nil, m.beforeReload)
	if err != nil {
		return err
	}
	reload := func(ctx context.Context, data []byte) error {
		return m.ctrlRequest(ctx, http.MethodPut, "/configs?force=true", map[string]string{"payload": string(data)}, nil)
	}
	// This pinned controller returns 400 on payload parse failure before
	// ApplyConfig. Re-applying the previous payload here would unnecessarily
	// disturb healthy connections. An ambiguous transport failure still rolls back.
	m.beginSwitch(true)
	defer m.endSwitch()
	err = reload(ctx, candidate.config)
	if errors.Is(err, controllerStatus(http.StatusBadRequest)) && ctx.Err() == nil && candidate.removeAIBackup() {
		err = reload(ctx, candidate.config)
		if err == nil {
			m.logAIBackupDisabled()
		}
	}
	if errors.Is(err, controllerStatus(http.StatusBadRequest)) {
		return errRejectedConfig
	}
	if err == nil {
		if st.automaticFavorites() && !m.profileChanged(st.ActiveSubscriptionID) && (!activateFavorites || st.SelectedNode == "") {
			if root, _, ok := findSelector(priorGroups); ok {
				if prior := routeLeaf(priorGroups, root); slices.Contains(st.FavoriteNodes, prior) {
					st.SelectedNode = prior
				}
			}
		} else if source == currentSubscription && st.Strategy == "auto" && !st.AutoFavoritesOnly &&
			profile == st.ActiveSubscriptionID && accepted != nil &&
			accepted.cachePath == candidate.cachePath && accepted.content == candidate.checked.content {
			candidate.autoNode = automaticChoiceForReload(priorGroups)
		}
		err = m.restoreSelection(ctx, st, candidate)
	}
	if err == nil {
		err = writeFileAtomic(file, candidate.config)
		if err == nil {
			err = m.acceptSubscription(candidate, commit)
		}
	}
	if err != nil {
		// The controller might already have applied the payload when the
		// transport was canceled. Restore the former runtime and file.
		revert, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		rollback := reload(revert, previous)
		restoreFile := writeFileAtomic(file, previous)
		if rollback == nil {
			rollback = errors.Join(m.restoreGroups(revert, priorGroups), m.SetMode(revert, liveMode))
		}
		m.uncertainConfig = rollback != nil || restoreFile != nil
		return errors.Join(err, rollback, restoreFile)
	}
	m.uncertainConfig = false
	m.mu.Lock()
	m.loadedSubURL = st.EffectiveSourceKey()
	m.loadedProfileID = st.ActiveSubscriptionID
	m.loadedInterface = candidate.physicalInterface
	m.liveMode = st.Mode
	m.mu.Unlock()
	m.cacheMu.Lock()
	m.hasProviders = candidate.hasProviders
	m.clearCatalogLocked()
	m.cacheMu.Unlock()
	return nil
}

func (m *MihomoProcess) profileChanged(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadedProfileID != "" && m.loadedProfileID != id
}

func ValidateSubscriptionAddress(address string, local bool) error {
	if local {
		return validateLocalSubscriptionAddress(address)
	}
	return validateSubscriptionAddress(address, false)
}
