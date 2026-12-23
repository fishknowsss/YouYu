package biz

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var fineGrainedPolicyGroups = []string{"AI", "开发平台", "Telegram", "Discord", "国际媒体"}

var fineGrainedPolicyGroupSet = map[string]bool{
	"AI":       true,
	"开发平台":     true,
	"Telegram": true,
	"Discord":  true,
	"国际媒体":     true,
}

var managedPolicyGroupSet = map[string]bool{
	"AI":       true,
	"开发平台":     true,
	"Telegram": true,
	"Discord":  true,
	"国际媒体":     true,
	"验证码":      true,
	"苹果服务":     true,
	"微软服务":     true,
}

func isFineGrainedPolicyGroup(name string) bool {
	return fineGrainedPolicyGroupSet[name]
}

func clonePolicyGroupSelections(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	return maps.Clone(in)
}

func policyGroupSelectionsEqual(a, b map[string]string) bool {
	return maps.Equal(a, b)
}

func normalizePolicyGroupSelections(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	var out map[string]string
	for _, group := range fineGrainedPolicyGroups {
		raw, ok := in[group]
		if !ok {
			continue
		}
		target := strings.TrimSpace(raw)
		if target == "" || utf8.RuneCountInString(target) > 256 || strings.IndexFunc(target, unicode.IsControl) >= 0 {
			continue
		}
		if out == nil {
			out = make(map[string]string, len(in))
		}
		out[group] = target
	}
	return out
}

func resolveGroupExitNode(groups map[string]mihomoProxyItem, target, fallbackMain string) string {
	cur := strings.TrimSpace(target)
	if cur == "" {
		return fallbackMain
	}
	visited := make(map[string]bool, 8)
	for cur != "" && !visited[cur] {
		visited[cur] = true
		if cur == "DIRECT" || cur == "REJECT" || cur == "REJECT-DROP" {
			return cur
		}
		item, ok := groups[cur]
		if !ok {
			if builtInProxyNames[cur] || IsBlockedSelectableNodeName(cur) {
				return ""
			}
			return cur
		}
		if item.Now != "" && item.Now != cur {
			cur = item.Now
			continue
		}
		if len(item.All) > 0 {
			if leaf := firstSelectableNode(groups, item.All, map[string]bool{}); leaf != "" {
				return leaf
			}
		}
		break
	}
	return fallbackMain
}

func buildPolicyGroupViews(ruleProfile string, running bool, liveGroups map[string]mihomoProxyItem, defaults map[string]string, currentMainNode string, saved map[string]string) []PolicyGroupView {
	if ruleProfile != "ruleset" {
		return []PolicyGroupView{}
	}
	out := make([]PolicyGroupView, 0, len(fineGrainedPolicyGroups))
	for _, name := range fineGrainedPolicyGroups {
		if running {
			defaultTarget := defaults[name]
			if defaultTarget == "" {
				if item, ok := liveGroups[name]; ok && len(item.All) > 0 {
					defaultTarget = item.All[0]
				}
			}
			if defaultTarget == "" {
				defaultTarget = SelectorName
			}
			current := liveGroups[name].Now
			if current == "" {
				current = defaultTarget
			}
			isCustom := current != defaultTarget
			resolved := resolveGroupExitNode(liveGroups, current, currentMainNode)
			out = append(out, PolicyGroupView{
				Name:          name,
				Current:       current,
				DefaultTarget: defaultTarget,
				IsCustom:      isCustom,
				ResolvedNode:  resolved,
				Options:       dedupeStrings([]string{defaultTarget, "DIRECT"}),
			})
			continue
		}
		defaultTarget := SelectorName
		current := defaultTarget
		isCustom := false
		resolved := ""
		if savedTarget := strings.TrimSpace(saved[name]); savedTarget != "" && savedTarget != defaultTarget {
			current = savedTarget
			isCustom = true
			if savedTarget == "DIRECT" {
				resolved = "DIRECT"
			}
		}
		out = append(out, PolicyGroupView{
			Name:          name,
			Current:       current,
			DefaultTarget: defaultTarget,
			IsCustom:      isCustom,
			ResolvedNode:  resolved,
			Options:       dedupeStrings([]string{defaultTarget, "DIRECT"}),
		})
	}
	return out
}

func (m *MihomoProcess) restorePolicyGroupSelections(ctx context.Context, selections map[string]string) error {
	if len(selections) == 0 {
		return nil
	}
	groups, err := m.readGroups(ctx)
	if err != nil {
		return err
	}
	for _, group := range fineGrainedPolicyGroups {
		target := strings.TrimSpace(selections[group])
		if target == "" {
			continue
		}
		item, ok := groups[group]
		if !ok || len(item.All) == 0 {
			continue
		}
		if item.Now == target || !slices.Contains(item.All, target) {
			continue
		}
		if err := m.setGroup(ctx, group, target); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
	return nil
}

func (s *Service) selectGroupNode(ctx context.Context, group, node string) (AppSnapshot, error) {
	group = strings.TrimSpace(group)
	if !isFineGrainedPolicyGroup(group) {
		return AppSnapshot{}, errors.New("不支持切换该策略组")
	}
	node = strings.TrimSpace(node)
	if utf8.RuneCountInString(node) > 256 || strings.IndexFunc(node, unicode.IsControl) >= 0 {
		return AppSnapshot{}, errors.New("节点名称无效")
	}

	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}

	before, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	snap := s.cloud.Load().active()
	effective := withCloudConfig(before, snap)
	if effective.RuleProfile != "ruleset" {
		return AppSnapshot{}, errors.New("仅智能规则模式支持细分策略组切换")
	}

	next := cloneSettings(before)
	if s.isRunning() {
		groups, err := s.mihomo.readGroups(ctx)
		if err != nil {
			return AppSnapshot{}, err
		}
		item, ok := groups[group]
		if !ok || len(item.All) == 0 {
			return AppSnapshot{}, errors.New("当前配置不包含该策略组")
		}
		defaultTarget := item.All[0]
		target := node
		reset := target == "" || target == defaultTarget
		if reset {
			target = defaultTarget
		} else {
			if target != "DIRECT" && !strategyTargetSet[target] && IsBlockedSelectableNodeName(target) {
				return AppSnapshot{}, errors.New("节点名称无效")
			}
			if !slices.Contains(item.All, target) {
				return AppSnapshot{}, errors.New("该策略组不支持所选节点")
			}
		}
		if reset {
			if next.PolicyGroupSelections != nil {
				delete(next.PolicyGroupSelections, group)
				if len(next.PolicyGroupSelections) == 0 {
					next.PolicyGroupSelections = nil
				}
			}
		} else {
			if next.PolicyGroupSelections == nil {
				next.PolicyGroupSelections = map[string]string{}
			}
			next.PolicyGroupSelections[group] = target
		}
		next = normalizeSettings(next, currentSettingsVersion)

		changed := item.Now != target
		if changed {
			if err := s.mihomo.setGroup(ctx, group, target); err != nil {
				return AppSnapshot{}, err
			}
		}
		if err := s.settings.save(next); err != nil {
			if changed && item.Now != "" {
				rollback, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = s.mihomo.setGroup(rollback, group, item.Now)
			}
			return AppSnapshot{}, err
		}
		if changed {
			item.Now = target
			groups[group] = item
			if next.CloseConnectionsOnNodeSwitch {
				_ = s.mihomo.CloseGroupConnections(ctx, group)
				_ = s.mihomo.FlushDNSCache(ctx)
			}
		}
		s.notifyDesktop()
		s.notifySettingsChanged(next)
		return s.readSnapshot(ctx, groups)
	}

	defaultTarget := SelectorName
	reset := node == "" || node == defaultTarget
	if reset {
		if next.PolicyGroupSelections != nil {
			delete(next.PolicyGroupSelections, group)
			if len(next.PolicyGroupSelections) == 0 {
				next.PolicyGroupSelections = nil
			}
		}
	} else {
		if node != "DIRECT" && !strategyTargetSet[node] && IsBlockedSelectableNodeName(node) {
			return AppSnapshot{}, errors.New("节点名称无效")
		}
		if next.PolicyGroupSelections == nil {
			next.PolicyGroupSelections = map[string]string{}
		}
		next.PolicyGroupSelections[group] = node
	}
	next = normalizeSettings(next, currentSettingsVersion)
	if err := s.settings.save(next); err != nil {
		return AppSnapshot{}, err
	}
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}
