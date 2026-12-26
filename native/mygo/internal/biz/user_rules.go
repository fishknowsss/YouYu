package biz

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxUserRules = 500

func normalizeUserRuleType(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "DOMAIN":
		return "DOMAIN", nil
	case "DOMAIN-SUFFIX":
		return "DOMAIN-SUFFIX", nil
	case "DOMAIN-KEYWORD":
		return "DOMAIN-KEYWORD", nil
	case "IP-CIDR":
		return "IP-CIDR", nil
	case "PROCESS-NAME":
		return "PROCESS-NAME", nil
	case "PROCESS-PATH":
		return "PROCESS-PATH", nil
	default:
		return "", errors.New("规则类型无效")
	}
}

func normalizeUserRuleAction(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "DIRECT":
		return "DIRECT", nil
	case "PROXY":
		return "PROXY", nil
	case "REJECT":
		return "REJECT", nil
	default:
		return "", errors.New("规则动作无效")
	}
}

func isValidRuleDomain(host string) bool {
	if host == "" || len(host) > 253 || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

func normalizeUserRuleValue(ruleType, raw string) (string, error) {
	typ, err := normalizeUserRuleType(ruleType)
	if err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > 256 || strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return "", errors.New("规则匹配内容无效")
	}
	if strings.ContainsAny(trimmed, ",;") {
		return "", errors.New("规则匹配内容不能包含逗号或分号")
	}
	switch typ {
	case "DOMAIN", "DOMAIN-SUFFIX":
		if strings.IndexFunc(trimmed, unicode.IsSpace) >= 0 {
			return "", errors.New("域名不能包含空格")
		}
		v := strings.ToLower(trimmed)
		if typ == "DOMAIN-SUFFIX" {
			v = strings.TrimPrefix(v, "*.")
			v = strings.TrimLeft(v, ".")
		}
		v = strings.TrimRight(v, ".")
		if !isValidRuleDomain(v) {
			return "", errors.New("请输入有效的域名")
		}
		return v, nil
	case "DOMAIN-KEYWORD":
		if strings.IndexFunc(trimmed, unicode.IsSpace) >= 0 {
			return "", errors.New("域名关键词不能包含空格")
		}
		return strings.ToLower(trimmed), nil
	case "IP-CIDR":
		if strings.IndexFunc(trimmed, unicode.IsSpace) >= 0 {
			return "", errors.New("IP 网段不能包含空格")
		}
		if prefix, err := netip.ParsePrefix(trimmed); err == nil {
			if prefix.Addr().Is4In6() {
				return "", errors.New("请输入有效的 IP 或 CIDR 网段")
			}
			return prefix.Masked().String(), nil
		}
		if addr, err := netip.ParseAddr(trimmed); err == nil {
			unmapped := addr.Unmap()
			bits := 32
			if unmapped.Is6() {
				bits = 128
			}
			return netip.PrefixFrom(unmapped, bits).String(), nil
		}
		return "", errors.New("请输入有效的 IP 或 CIDR 网段")
	case "PROCESS-NAME":
		if strings.ContainsAny(trimmed, `/\:`) {
			return "", errors.New("进程名不能包含路径分隔符")
		}
		return trimmed, nil
	case "PROCESS-PATH":
		if !strings.ContainsAny(trimmed, `/\`) {
			return "", errors.New("请输入包含路径分隔符的完整进程路径")
		}
		return trimmed, nil
	default:
		return "", errors.New("规则类型无效")
	}
}

func userRuleDedupKey(ruleType, value string) string {
	return ruleType + "|" + strings.ToLower(value)
}

func cloneUserRules(in []UserRule) []UserRule {
	if len(in) == 0 {
		return []UserRule{}
	}
	return slices.Clone(in)
}

func userRulesEqual(a, b []UserRule) bool {
	return slices.Equal(a, b)
}

func normalizeUserRules(in []UserRule) []UserRule {
	if len(in) == 0 {
		return []UserRule{}
	}
	seenID := make(map[string]bool, len(in))
	seenKey := make(map[string]bool, len(in))
	out := make([]UserRule, 0, len(in))
	for _, raw := range in {
		typ, err := normalizeUserRuleType(raw.Type)
		if err != nil {
			continue
		}
		action, err := normalizeUserRuleAction(raw.Action)
		if err != nil {
			continue
		}
		val, err := normalizeUserRuleValue(typ, raw.Value)
		if err != nil {
			continue
		}
		key := userRuleDedupKey(typ, val)
		if seenKey[key] {
			continue
		}
		id := strings.TrimSpace(raw.ID)
		if id == "" || !profileIDPattern.MatchString(id) || seenID[id] {
			id = "rule-" + randomHex(6)
			for seenID[id] {
				id = "rule-" + randomHex(6)
			}
		}
		seenID[id] = true
		seenKey[key] = true
		out = append(out, UserRule{
			ID:        id,
			Type:      typ,
			Value:     val,
			Action:    action,
			CreatedAt: strings.TrimSpace(raw.CreatedAt),
		})
		if len(out) >= maxUserRules {
			break
		}
	}
	return out
}

func userRuleTarget(action, proxyTarget string) string {
	switch action {
	case "DIRECT":
		return "DIRECT"
	case "REJECT":
		return "REJECT"
	default:
		if proxyTarget != "" {
			return proxyTarget
		}
		return SelectorName
	}
}

func buildUserRuleLines(rules []UserRule, proxyTarget string) []string {
	if len(rules) == 0 {
		return nil
	}
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		typ, err := normalizeUserRuleType(r.Type)
		if err != nil {
			continue
		}
		action, err := normalizeUserRuleAction(r.Action)
		if err != nil {
			continue
		}
		val, err := normalizeUserRuleValue(typ, r.Value)
		if err != nil {
			continue
		}
		if typ == "IP-CIDR" {
			prefix, err := netip.ParsePrefix(val)
			if err != nil {
				continue
			}
			ruleKind := "IP-CIDR"
			if prefix.Addr().Is6() {
				ruleKind = "IP-CIDR6"
			}
			out = append(out, ruleKind+","+val+","+userRuleTarget(action, proxyTarget)+",no-resolve")
			continue
		}
		out = append(out, typ+","+val+","+userRuleTarget(action, proxyTarget))
	}
	return out
}

func (s *Service) addUserRule(ctx context.Context, in UserRuleInput) (AppSnapshot, error) {
	typ, err := normalizeUserRuleType(in.Type)
	if err != nil {
		return AppSnapshot{}, err
	}
	action, err := normalizeUserRuleAction(in.Action)
	if err != nil {
		return AppSnapshot{}, err
	}
	val, err := normalizeUserRuleValue(typ, in.Value)
	if err != nil {
		return AppSnapshot{}, err
	}

	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}

	before, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	next := cloneSettings(before)
	key := userRuleDedupKey(typ, val)
	nowStr := formatISOMillis(time.Now())
	updatedIdx := -1
	for i := range next.UserRules {
		if userRuleDedupKey(next.UserRules[i].Type, next.UserRules[i].Value) == key {
			updatedIdx = i
			break
		}
	}
	if updatedIdx >= 0 {
		if next.UserRules[updatedIdx].Action == action && next.UserRules[updatedIdx].Value == val {
			return s.ReadSnapshot(ctx)
		}
		next.UserRules[updatedIdx].Action = action
		next.UserRules[updatedIdx].Value = val
		next.UserRules[updatedIdx].CreatedAt = nowStr
	} else {
		if len(next.UserRules) >= maxUserRules {
			return AppSnapshot{}, errors.New("自定义规则数量已达上限")
		}
		id := "rule-" + randomHex(6)
		for slices.ContainsFunc(next.UserRules, func(r UserRule) bool { return r.ID == id }) {
			id = "rule-" + randomHex(6)
		}
		next.UserRules = append([]UserRule{{
			ID:        id,
			Type:      typ,
			Value:     val,
			Action:    action,
			CreatedAt: nowStr,
		}}, next.UserRules...)
	}
	next = normalizeSettings(next, currentSettingsVersion)

	if err := s.applyUserRulesLocked(ctx, next); err != nil {
		return AppSnapshot{}, err
	}
	return s.ReadSnapshot(ctx)
}

func (s *Service) removeUserRule(ctx context.Context, id string) (AppSnapshot, error) {
	id = strings.TrimSpace(id)
	if id == "" || !profileIDPattern.MatchString(id) {
		return AppSnapshot{}, errors.New("规则标识无效")
	}

	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}

	before, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	next := cloneSettings(before)
	idx := slices.IndexFunc(next.UserRules, func(r UserRule) bool { return r.ID == id })
	if idx < 0 {
		return AppSnapshot{}, errors.New("规则不存在")
	}
	next.UserRules = append(next.UserRules[:idx], next.UserRules[idx+1:]...)
	next = normalizeSettings(next, currentSettingsVersion)

	if err := s.applyUserRulesLocked(ctx, next); err != nil {
		return AppSnapshot{}, err
	}
	return s.ReadSnapshot(ctx)
}

// Hot-reload rules in place without closing unrelated active connections.
func (s *Service) applyUserRulesLocked(ctx context.Context, next AppSettings) error {
	if err := s.checkMutation(); err != nil {
		return err
	}
	rules := cloneUserRules(next.UserRules)
	commit := func() error {
		_, updated, err := s.commitLocalSettings(func(cur AppSettings) (AppSettings, error) {
			merged := cloneSettings(cur)
			merged.UserRules = cloneUserRules(rules)
			return normalizeSettings(merged, currentSettingsVersion), nil
		}, nil)
		if err == nil {
			next = updated
		}
		return err
	}
	if s.isRunning() {
		if err := s.reloadSubscription(ctx, next, nil, currentSubscription, commit, nil); err != nil {
			return err
		}
	} else {
		if err := commit(); err != nil {
			return err
		}
	}
	s.clearNetworkOverview()
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return nil
}
