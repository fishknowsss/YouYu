package biz

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type selectionStep struct {
	group    string
	name     string
	required bool
}

func resolveSelectionStepsForGroup(proxies map[string]mihomoProxyItem, group, target string) []selectionStep {
	top := proxies[group].All
	for _, n := range top {
		if n == target {
			return []selectionStep{{group: group, name: target, required: true}}
		}
	}
	var findPath func(names []string, visited map[string]bool) []string
	findPath = func(names []string, visited map[string]bool) []string {
		for _, n := range names {
			item, ok := proxies[n]
			if !ok || len(item.All) == 0 || builtInProxyNames[n] || visited[n] {
				continue
			}
			for _, child := range item.All {
				if child == target {
					return []string{n}
				}
			}
			visited[n] = true
			if sub := findPath(item.All, visited); sub != nil {
				return append([]string{n}, sub...)
			}
		}
		return nil
	}
	path := findPath(top, map[string]bool{group: true})
	if len(path) == 0 {
		return nil
	}
	steps := []selectionStep{{group: path[len(path)-1], name: target, required: true}}
	for i := len(path) - 2; i >= 0; i-- {
		steps = append(steps, selectionStep{group: path[i], name: path[i+1], required: true})
	}
	steps = append(steps, selectionStep{group: group, name: path[0], required: true})
	return steps
}

// An automatic group's "now" is its current best node, not a manual pin.
func (item mihomoProxyItem) automatic() bool {
	return strings.EqualFold(item.Type, "URLTest") || strings.EqualFold(item.Type, "url-test") || strings.EqualFold(item.Type, "Fallback")
}

func nodeSelectionSteps(groups map[string]mihomoProxyItem, name string) ([]selectionStep, error) {
	root, _, ok := findSelector(groups)
	if !ok {
		return nil, errors.New("mihomo selector missing")
	}
	steps := resolveSelectionStepsForGroup(groups, root, name)
	if len(steps) == 0 {
		return nil, errors.New("mihomo node missing")
	}
	chosen := make(map[string]bool, len(steps))
	for _, step := range steps {
		chosen[step.group] = true
	}
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		item := groups[group]
		if chosen[group] || len(item.All) == 0 || builtInProxyNames[group] || item.automatic() {
			continue
		}
		// GLOBAL can follow the primary selector instead of persisting the
		// same leaf again on every switch. Never create a path back to itself.
		if group == "GLOBAL" && root != "GLOBAL" && slices.Contains(item.All, root) {
			steps = append(steps, selectionStep{group: group, name: root, required: true})
			chosen[group] = true
			continue
		}
		if strings.EqualFold(item.Type, "LoadBalance") || strings.EqualFold(item.Type, "Relay") {
			continue
		}
		for _, step := range resolveSelectionStepsForGroup(groups, group, name) {
			if chosen[step.group] || groups[step.group].automatic() {
				continue
			}
			step.required = slices.Contains(effectiveCurrentGroups, step.group)
			chosen[step.group] = true
			steps = append(steps, step)
		}
	}
	return steps, nil
}

func (m *MihomoProcess) setGroup(ctx context.Context, group, name string) error {
	path := "/proxies/" + url.PathEscape(group)
	if name == "" {
		return m.ctrlRequest(ctx, http.MethodDelete, path, nil, nil)
	}
	return m.ctrlRequest(ctx, http.MethodPut, path, map[string]string{"name": name}, nil)
}

// The bundled core's PUT commits synchronously. Check the resulting route
// once and reuse it for the UI response. Undo changed groups in reverse order
// if a required step, verification or persistence fails.
func (m *MihomoProcess) updateSelection(ctx context.Context, groups map[string]mihomoProxyItem, steps []selectionStep, expected string, commit func() error) (live map[string]mihomoProxyItem, changed bool, err error) {
	var undo []selectionStep
	defer func() {
		if err == nil || len(undo) == 0 {
			return
		}
		rollback, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		for i := len(undo) - 1; i >= 0; i-- {
			if e := m.setGroup(rollback, undo[i].group, undo[i].name); e != nil {
				err = errors.Join(err, errors.New("恢复原节点失败"))
			}
		}
	}()
	for _, step := range steps {
		item := groups[step.group]
		previous := item.Now
		if item.automatic() {
			previous = item.Fixed
		}
		if previous == step.name {
			continue
		}
		if e := m.setGroup(ctx, step.group, step.name); e != nil {
			if step.required || ctx.Err() != nil {
				return nil, false, e
			}
			continue
		}
		changed = true
		if previous != "" || item.automatic() {
			undo = append(undo, selectionStep{group: step.group, name: previous})
		}
	}
	live = groups
	if expected != "" {
		if changed {
			live, err = m.readGroups(ctx)
			if err != nil {
				return nil, false, err
			}
		}
		sel, _ := findCurrentSelector(live)
		if resolveCurrentNode(live, sel) != expected {
			return nil, false, errors.New("mihomo node selection not applied")
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, false, err
	}
	if commit != nil {
		err = commit()
	}
	return live, changed, err
}

func (m *MihomoProcess) selectNode(ctx context.Context, name string, commit func() error) (map[string]mihomoProxyItem, bool, error) {
	if IsBlockedSelectableNodeName(name) {
		return nil, false, errors.New("mihomo node missing")
	}
	groups, err := m.readGroups(ctx)
	if err != nil {
		return nil, false, err
	}
	steps, err := nodeSelectionSteps(groups, name)
	if err != nil {
		return nil, false, err
	}
	return m.updateSelection(ctx, groups, steps, name, commit)
}

func (m *MihomoProcess) SelectNode(ctx context.Context, name string) error {
	_, _, err := m.selectNode(ctx, name, nil)
	return err
}

func (m *MihomoProcess) SelectStrategy(ctx context.Context, strategy string) error {
	target, ok := StrategyTargets[strategy]
	if !ok {
		return errors.New("无效的节点策略")
	}
	groups, err := m.readGroups(ctx)
	if err != nil {
		return err
	}
	root, _, ok := findSelector(groups)
	if !ok {
		return errors.New("mihomo selector missing")
	}
	steps := resolveSelectionStepsForGroup(groups, root, target)
	if len(steps) == 0 {
		// Preserve subscriptions without YouYu's named strategy groups.
		return nil
	}
	if group := groups[target]; group.automatic() && group.Fixed != "" {
		steps = append([]selectionStep{{group: target, required: true}}, steps...)
	}
	if root != "GLOBAL" && slices.Contains(groups["GLOBAL"].All, root) {
		steps = append(steps, selectionStep{group: "GLOBAL", name: root, required: true})
	}
	_, _, err = m.updateSelection(ctx, groups, steps, "", nil)
	return err
}
