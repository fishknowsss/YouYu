package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

type offlineRuleProvider struct {
	Type     string   `json:"type"`
	Path     string   `json:"path"`
	Behavior string   `json:"behavior"`
	Format   string   `json:"format"`
	Payload  []string `json:"payload"`
}
type ruleConfiguration struct {
	Rules     []string                       `json:"rules"`
	Providers map[string]offlineRuleProvider `json:"rule-providers"`
	Proxies   []struct{ Name string }        `json:"proxies"`
	Groups    []struct {
		Name   string
		Type   string
		Hidden bool
		All    []string `json:"proxies"`
	} `json:"proxy-groups"`
}

func (s *Service) ruleConfiguration(st AppSettings, running bool) (ruleConfiguration, bool, error) {
	var cfg ruleConfiguration
	if running && s.mihomo.LoadedSubscriptionURL() == st.EffectiveSourceKey() {
		rec := s.mihomo.lastAcceptedConfig(nil, false)
		if rec != nil {
			data, err := regularFile(filepath.Join(s.mihomo.workDir(), "config.yaml"), 32<<20)
			if err == nil && sha256.Sum256(data) == rec.rendered && json.Unmarshal(data, &cfg) == nil {
				return cfg, false, nil
			}
		}
	}
	in := MihomoConfigInput{Mode: st.Mode, SubscriptionURL: st.EffectiveSourceKey(), RuleProfile: st.RuleProfile, AdBlockEnabled: st.AdBlockEnabled, UserRules: st.UserRules}
	if st.automaticFavorites() {
		in.FavoriteNodes = st.FavoriteNodes
	}
	var body []byte
	var err error
	if p := st.ActiveSubscription(); p != nil {
		switch p.Kind {
		case "yaml":
			body, err = readSubscriptionYAML(s.opts.DataDir, *p)
		case "manual":
			body = []byte(p.NodeLinks)
		default:
			path := filepath.Join(s.mihomo.workDir(), subscriptionCacheName(st.EffectiveSourceKey()))
			if p.ContentHash != "" {
				path = subscriptionSourcePath(s.opts.DataDir, *p)
			}
			body, err = regularFile(path, maxSubscriptionBody)
			if err == nil && p.ContentHash != "" && subscriptionDigest(body) != p.ContentHash {
				return cfg, false, errors.New("订阅原文校验失败")
			}
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return cfg, false, errors.New("无法读取本机订阅，请重新导入或更新")
		}
	}
	var parsed map[string]any
	if len(body) > 0 {
		parsed = parseSubscription(body)
		if parsed == nil {
			if !isProviderList(body) {
				return cfg, false, errors.New("本机订阅格式异常，请重新更新")
			}
			in.ProviderFile = "provider-" + subscriptionDigest(body) + ".txt"
		}
	}
	data, _, err := renderConfig(in, parsed)
	if err != nil {
		return cfg, false, err
	}
	if json.Unmarshal(data, &cfg) != nil {
		return cfg, false, errors.New("无法读取本机规则配置")
	}
	return cfg, running || (st.HasActiveSource() && len(body) == 0), nil
}

func (cfg ruleConfiguration) offlineGroups(st AppSettings, nodes []ProxyNode) map[string]mihomoProxyItem {
	groups := make(map[string]mihomoProxyItem, len(cfg.Groups))
	for _, g := range cfg.Groups {
		item := mihomoProxyItem{Type: g.Type, All: g.All, Hidden: g.Hidden}
		if g.Type == "select" && len(g.All) > 0 {
			item.Now = g.All[0]
		}
		groups[g.Name] = item
	}
	current := rememberedCurrentNode(st)
	root, _, _ := findSelector(groups)
	for _, step := range resolveSelectionStepsForGroup(groups, root, current) {
		item := groups[step.group]
		item.Now = step.name
		groups[step.group] = item
	}
	if st.RuleProfile != "ruleset" {
		return groups
	}
	if media, backup := groups[mediaSelector], groups[mediaBackup]; media.Hidden && backup.Hidden && MatchNodeRegion(current).Code == "JP" {
		media.Now = mediaBackup
		groups[mediaSelector] = media
		if len(backup.All) == 1 {
			backup.Now = backup.All[0]
			groups[mediaBackup] = backup
		}
	}
	for _, r := range cfg.Rules {
		selector, ok := strings.CutPrefix(r, "RULE-SET,OpenAI,")
		if !ok {
			continue
		}
		group, exists := groups[selector]
		if !exists {
			break
		}
		if st.AIExit == "fixed" && st.AINode != "" && (slices.ContainsFunc(nodes, func(n ProxyNode) bool { return n.Name == st.AINode }) || slices.ContainsFunc(cfg.Proxies, func(n struct{ Name string }) bool { return n.Name == st.AINode })) {
			group.Now = st.AINode
		} else if st.AIExit != "follow" && IsAIRestrictedNode(current) {
			for _, name := range group.All {
				if candidate, ok := groups[name]; ok && candidate.Hidden && candidate.automatic() {
					group.Now = name
					break
				}
			}
		}
		groups[selector] = group
		break
	}
	return groups
}

type ruleQuery struct {
	host          string
	addr          netip.Addr
	process, path string
}

func (q ruleQuery) providerMatches(ctx context.Context, dir string, p offlineRuleProvider, noResolve bool) (matched, known bool) {
	if p.Behavior == "domain" && q.addr.IsValid() {
		return false, true
	}
	if p.Behavior == "ipcidr" && !q.addr.IsValid() {
		return false, noResolve
	}
	lines := p.Payload
	if p.Type != "inline" {
		path := filepath.Clean(p.Path)
		switch filepath.Dir(path) {
		case "rulesets":
			if !slices.ContainsFunc(ruleSetDefs, func(def ruleSetDef) bool { return def.Name+".mrs" == filepath.Base(path) }) {
				return false, false
			}
		case "rule-providers":
			if !scopedProvider.MatchString(filepath.Base(path)) {
				return false, false
			}
		default:
			return false, false
		}
		if info, err := os.Lstat(filepath.Join(dir, filepath.Dir(path))); err != nil || !info.IsDir() {
			return false, false
		}
		data, err := regularFile(filepath.Join(dir, path), ruleProviderSizeLimitBytes)
		if err != nil {
			return false, false
		}
		switch strings.ToLower(p.Format) {
		case "mrs":
			valid, hit := readMRS(data, p.Behavior, q.host, q.addr)
			return hit, valid
		case "text":
			lines = strings.Split(string(data), "\n")
		case "yaml", "":
			var doc struct {
				Payload []string `yaml:"payload"`
			}
			if yaml.Unmarshal(data, &doc) != nil {
				return false, false
			}
			lines = doc.Payload
		default:
			return false, false
		}
	}
	known = len(lines) > 0
	for _, raw := range lines {
		if ctx.Err() != nil {
			return false, false
		}
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		switch p.Behavior {
		case "domain":
			if suffix, ok := strings.CutPrefix(line, "+."); ok {
				if domainMatchesSuffix(q.host, suffix) {
					return true, true
				}
			} else if strings.HasPrefix(line, ".") {
				if strings.HasSuffix(q.host, strings.ToLower(line)) {
					return true, true
				}
			} else if strings.Contains(line, "*") {
				labels, pattern := strings.Split(q.host, "."), strings.Split(line, ".")
				if q.host != "" && slices.EqualFunc(labels, pattern, func(name, part string) bool {
					return part == "*" || strings.EqualFold(name, part)
				}) {
					return true, true
				}
			} else if strings.EqualFold(q.host, line) {
				return true, true
			}
		case "ipcidr":
			prefix, err := netip.ParsePrefix(line)
			if err != nil {
				known = false
			} else if prefix.Contains(q.addr) {
				return true, true
			}
		case "classical":
			typ, value, _ := strings.Cut(line, ",")
			value, _, _ = strings.Cut(value, ",")
			if !supportedCustomRuleTypes[typ] || typ == "IP-CIDR" && !q.addr.IsValid() && !noResolve || typ == "PROCESS-NAME" && q.process == "" || typ == "PROCESS-PATH" && q.path == "" {
				known = false
				continue
			}
			_, _, _, hit := matchRuleLine(typ+","+value+",DIRECT", q.host, q.addr, q.addr.IsValid(), q.process, q.path)
			if hit {
				return true, true
			}
		default:
			return false, false
		}
	}
	return false, known
}
