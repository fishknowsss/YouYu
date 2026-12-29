package biz

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
)

const favoriteGroup = "YouYu 收藏节点"

var errNoFavorite = errors.New("没有可用的收藏节点，请先收藏其他节点或关闭「仅使用收藏节点」")

func (st AppSettings) automaticFavorites() bool {
	return st.Strategy == "auto" && st.AutoFavoritesOnly
}

func exactNodeFilter(names []string) string {
	exact := make([]string, 0, len(names))
	for _, name := range names {
		if IsBlockedSelectableNodeName(name) || builtInProxyNames[name] || strategyTargetSet[name] {
			continue
		}
		// Mihomo splits filters at literal backticks before parsing regexp2.
		exact = append(exact, strings.ReplaceAll(regexp.QuoteMeta(name), "\x60", `\x60`))
	}
	if len(exact) == 0 {
		return ""
	}
	return `\A(?:` + strings.Join(exact, "|") + `)\z`
}

// A URLTest pin is only a hint: the core can leave that node when it
// fails. A filtered selector cannot escape the allowlist, even during a
// provider update before the app next observes membership.
func addFavoritePolicy(cfg map[string]any, names []string, managed bool) error {
	filter := exactNodeFilter(names)
	if filter == "" {
		return errNoFavorite
	}
	group := map[string]any{
		"name": favoriteGroup, "hidden": true, "type": "select",
		"include-all": true, "empty-fallback": "REJECT",
		"filter": filter,
	}
	groups, _ := cfg["proxy-groups"].([]any)
	if managed {
		for i, raw := range groups {
			item, _ := raw.(map[string]any)
			if item["name"] == StrategyTargets["auto"] {
				group["name"] = StrategyTargets["auto"]
				groups[i] = group
				return nil
			}
		}
		return errNoFavorite
	}
	target := findPrimaryProxyTarget(cfg)
	const original = "YouYu 原策略"
	conflict := func(raw any) bool {
		item, _ := raw.(map[string]any)
		return item["name"] == favoriteGroup || item["name"] == original
	}
	proxies, _ := cfg["proxies"].([]any)
	if slices.ContainsFunc(groups, conflict) || slices.ContainsFunc(proxies, conflict) {
		return errors.New("订阅中已有同名的收藏节点组，请更换组名")
	}
	for _, raw := range groups {
		item, _ := raw.(map[string]any)
		if item["name"] != target {
			continue
		}
		if item["type"] == "select" {
			item["proxies"] = append([]string{favoriteGroup}, stringSliceField(item["proxies"])...)
			item["default-selected"] = favoriteGroup
		} else {
			// Raw subscriptions may route MATCH directly to a URLTest group.
			// Give that same rule target a selector without dropping its nodes.
			item["name"] = original
			groups = append(groups, map[string]any{"name": target, "type": "select", "proxies": []string{favoriteGroup, original}})
		}
		break
	}
	cfg["proxy-groups"] = append(groups, group)
	return nil
}

func favoriteSelector(groups map[string]mihomoProxyItem) (group, root string) {
	group = favoriteGroup
	if !groups[group].Hidden {
		group = StrategyTargets["auto"]
	}
	if !groups[group].Hidden || groups[group].Type != "Selector" {
		return "", ""
	}
	for name, item := range groups {
		if item.Type != "Selector" || !slices.Contains(item.All, group) {
			continue
		}
		if name == SelectorName {
			return group, name
		}
		if root == "" || root == "GLOBAL" || name != "GLOBAL" && name < root {
			root = name
		}
	}
	return group, root
}

func favoriteSteps(groups map[string]mihomoProxyItem, name string) ([]selectionStep, error) {
	group, root := favoriteSelector(groups)
	if root == "" || !slices.Contains(groups[group].All, name) || builtInProxyNames[name] {
		return nil, errNoFavorite
	}
	steps, err := nodeSelectionSteps(groups, root, group)
	if err != nil {
		return nil, errNoFavorite
	}
	return append([]selectionStep{{group: group, name: name}}, steps...), nil
}

// Restore without testing. Prefer the last legal choice and then the saved
// order within the preferred region, falling back to the other favorites.
func favoriteTarget(available []string, st AppSettings) string {
	allowed := make(map[string]bool, len(available))
	for _, name := range available {
		allowed[name] = !builtInProxyNames[name]
	}
	var preferred, fallback string
	for _, name := range st.FavoriteNodes {
		if !allowed[name] {
			continue
		}
		if name == st.SelectedNode {
			return name
		}
		if fallback == "" {
			fallback = name
		}
		if preferred == "" && IsNodeInPreferredRegion(name, st.AutoRegion) {
			preferred = name
		}
	}
	if preferred != "" {
		return preferred
	}
	return fallback
}

func (m *MihomoProcess) restoreFavorite(ctx context.Context, st AppSettings, preferLive bool, sample selectionSample, undo *rollbackStack) (map[string]mihomoProxyItem, bool, error) {
	groups, err := m.selectedGroups(ctx, nil, sample)
	if err != nil {
		return nil, false, err
	}
	group, root := favoriteSelector(groups)
	if current := routeLeaf(groups, root); preferLive && slices.Contains(st.FavoriteNodes, current) {
		st.SelectedNode = current
	}
	name := favoriteTarget(groups[group].All, st)
	if name == "" {
		return nil, false, errNoFavorite
	}
	steps, err := favoriteSteps(groups, name)
	if err != nil {
		return nil, false, err
	}
	// A membership-only update must not reset an independent download route.
	if !slices.ContainsFunc(steps, func(step selectionStep) bool { return groups[step.group].Now != step.name }) {
		return groups, false, ctx.Err()
	}
	return m.updateSelection(ctx, groups, steps, name, undo)
}

func (s *Service) favoriteDrift(node string) bool {
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	st := s.settings.current
	return st != nil && st.automaticFavorites() && st.Mode != "direct" && !slices.Contains(st.FavoriteNodes, node)
}

func (s *Service) replaceFavoritePolicyLocked(ctx context.Context, prev, next AppSettings, commit func(string) error) error {
	plan := buildSettingsPlan(prev, next, AppSettingsInput{}, "", true)
	return s.executeSettingsPlanLocked(ctx, &plan, nil, func() error {
		leaf, err := s.mihomo.fullCurrentNode(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(next.FavoriteNodes, leaf) {
			return errNoFavorite
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return commit(leaf)
	})
}
