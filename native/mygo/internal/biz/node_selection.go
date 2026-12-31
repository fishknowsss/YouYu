package biz

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

var errNodeMissing = errors.New("mihomo node missing")

type selectionStep struct {
	group string
	name  string
}

func resolveSelectionStepsForGroup(proxies map[string]mihomoProxyItem, group, target string) []selectionStep {
	top := proxies[group].All
	for _, n := range top {
		if n == target {
			return []selectionStep{{group: group, name: target}}
		}
	}
	var findPath func(names []string, visited map[string]bool) []string
	findPath = func(names []string, visited map[string]bool) []string {
		for _, n := range names {
			item, ok := proxies[n]
			if !ok || len(item.All) == 0 || builtInProxyNames[n] || item.releaseSelector(n) || builtInRuleGroupSet[n] || visited[n] {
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
	steps := []selectionStep{{group: path[len(path)-1], name: target}}
	for i := len(path) - 2; i >= 0; i-- {
		steps = append(steps, selectionStep{group: path[i], name: path[i+1]})
	}
	steps = append(steps, selectionStep{group: group, name: path[0]})
	return steps
}

// An automatic group's "now" is its current best node, not a manual pin.
func (item mihomoProxyItem) automatic() bool {
	return strings.EqualFold(item.Type, "URLTest") || strings.EqualFold(item.Type, "url-test") || strings.EqualFold(item.Type, "Fallback")
}

// Always read live choices and pins for rollback. A static catalog already
// knows which selector owns the route until the next config replacement.
func (m *MihomoProcess) selectionGroups(ctx context.Context, sample selectionSample) (map[string]mihomoProxyItem, string, error) {
	groups, err := m.selectedGroups(ctx, nil, sample)
	if err != nil {
		return nil, "", err
	}
	m.cacheMu.Lock()
	catalog, replacing := m.catalog, m.replacing
	m.cacheMu.Unlock()
	if !replacing && catalog != nil && catalog.providerVersion == 0 && len(groups[catalog.selector].All) > 0 {
		return groups, catalog.selector, nil
	}
	root, _, ok := findSelector(groups)
	if !ok {
		return nil, "", errors.New("mihomo selector missing")
	}
	return groups, root, nil
}

func nodeSelectionSteps(groups map[string]mihomoProxyItem, root, name string) ([]selectionStep, error) {
	steps := resolveSelectionStepsForGroup(groups, root, name)
	if len(steps) == 0 {
		return nil, errNodeMissing
	}
	chosen := make(map[string]bool, len(steps))
	for _, step := range steps {
		chosen[step.group] = true
	}
	// A service-specific selector sharing a leaf is not a main route.
	for _, group := range effectiveCurrentGroups {
		if group == "Final" && root == SelectorName {
			continue
		}
		item := groups[group]
		if chosen[group] || len(item.All) == 0 || builtInProxyNames[group] || item.releaseSelector(group) || builtInRuleGroupSet[group] || item.automatic() {
			continue
		}
		// GLOBAL can follow the primary selector instead of persisting the
		// same leaf again on every switch. Never create a path back to itself.
		if group == "GLOBAL" && root != "GLOBAL" && slices.Contains(item.All, root) {
			steps = append(steps, selectionStep{group: group, name: root})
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

// A selector can start on any default-selected member. If the compact
// read fails, replay the previous selections rather than guessing defaults.
func (m *MihomoProcess) restoreGroups(ctx context.Context, groups map[string]mihomoProxyItem) error {
	live, _ := m.readDesktopCatalog(ctx, "&state=1", false)
	var err error
	for name, group := range groups {
		var target string
		switch {
		case group.automatic():
			target = group.Fixed
		case strings.EqualFold(group.Type, "Selector") && len(group.All) > 0 && group.Now != live.Groups[name].Now:
			target = group.Now
		}
		if target != "" {
			err = errors.Join(err, m.setGroup(ctx, name, target))
		}
	}
	return err
}

// The bundled core's PUT commits synchronously. Check the resulting route
// once and reuse it for the UI response. Undo changed groups in reverse order
// if a required step, verification or persistence fails.
func (m *MihomoProcess) updateSelection(ctx context.Context, groups map[string]mihomoProxyItem, steps []selectionStep, expected string, undo *rollbackStack) (live map[string]mihomoProxyItem, changed bool, err error) {
	// Explicit selections and a new primary route supersede a temporary
	// download choice. Restore its default as part of the same rollback.
	if g := groups[releaseGroup]; g.releaseSelector(releaseGroup) && g.Now != g.All[0] {
		steps = append(steps, selectionStep{group: releaseGroup, name: g.All[0]})
	}
	// Hot updates share one rollback with mode, service and proxy changes.
	// Standalone controller calls own only the selection steps.
	if undo == nil {
		undo = &rollbackStack{}
		defer func() {
			if err != nil {
				err = undo.revert(err, 3*time.Second)
			}
		}()
	}
	for _, step := range steps {
		item := groups[step.group]
		previous := item.Now
		if item.automatic() {
			previous = item.Fixed
		}
		if previous == step.name {
			continue
		}
		// A lost response can mean the controller already changed the selector.
		if previous != "" || item.automatic() {
			undo.push(func(rb context.Context) error {
				if m.setGroup(rb, step.group, previous) != nil {
					return errors.New("恢复原节点失败")
				}
				return nil
			})
		}
		if e := m.setGroup(ctx, step.group, step.name); e != nil {
			return nil, false, e
		}
		changed = true
	}
	live = groups
	if expected != "" {
		if changed {
			live, err = m.selectedGroups(ctx, groups, nil)
			if err != nil {
				return nil, false, err
			}
		}
		sel, _ := findCurrentSelector(live)
		if resolveCurrentNode(live, sel) != expected {
			return nil, false, errors.New("mihomo node selection not applied")
		}
	}
	return live, changed, ctx.Err()
}

func (m *MihomoProcess) selectNode(ctx context.Context, name string, sample selectionSample, undo *rollbackStack) (map[string]mihomoProxyItem, bool, error) {
	if IsBlockedSelectableNodeName(name) {
		return nil, false, errNodeMissing
	}
	// A switch within the loaded config can reuse membership. Restoring
	// a selection must first check that the node still exists.
	m.cacheMu.Lock()
	catalog := m.catalog
	static := !m.hasProviders && !m.replacing
	m.cacheMu.Unlock()
	if sample != nil && static && catalog != nil && catalog.routes != nil {
		steps, err := nodeSelectionSteps(catalog.routes, catalog.selector, name)
		if err != nil {
			return nil, false, err
		}
		if !slices.ContainsFunc(steps, func(step selectionStep) bool { return catalog.routes[step.group].automatic() }) {
			groups, err := m.selectedGroups(ctx, catalog.routes, sample)
			if err != nil {
				return nil, false, err
			}
			return m.updateSelection(ctx, groups, steps, name, undo)
		}
	}
	groups, root, err := m.selectionGroups(ctx, sample)
	if err != nil {
		return nil, false, err
	}
	steps, err := nodeSelectionSteps(groups, root, name)
	if err != nil {
		return nil, false, err
	}
	return m.updateSelection(ctx, groups, steps, name, undo)
}

func (m *MihomoProcess) SelectNode(ctx context.Context, name string) error {
	_, _, err := m.selectNode(ctx, name, nil, nil)
	return err
}

// A raw subscription can have a custom selector, or just proxies and
// rules. Its synthetic GLOBAL starts with DIRECT, REJECT, the inline nodes,
// then the groups in file order. Prefer the subscription's working group.
func defaultSelection(groups map[string]mihomoProxyItem, root string) []selectionStep {
	item := groups[root]
	if !builtInProxyNames[item.Now] {
		return nil
	}
	if root == "GLOBAL" {
		for _, name := range item.All {
			group := groups[name]
			if len(group.All) != 0 && name != root && !group.releaseSelector(name) && !builtInRuleGroupSet[name] && group.Now != "" && !builtInProxyNames[group.Now] {
				return []selectionStep{{group: root, name: name}}
			}
		}
	}
	for _, name := range item.All {
		if !builtInProxyNames[name] && !groups[name].releaseSelector(name) && !builtInRuleGroupSet[name] && name != root && !IsBlockedSelectableNodeName(name) {
			return []selectionStep{{group: root, name: name}}
		}
	}
	return nil
}

func (m *MihomoProcess) selectStrategy(ctx context.Context, strategy string, sample selectionSample, undo *rollbackStack) error {
	target, ok := StrategyTargets[strategy]
	if !ok {
		return errors.New("无效的节点策略")
	}
	groups, root, err := m.selectionGroups(ctx, sample)
	if err != nil {
		return err
	}
	steps := resolveSelectionStepsForGroup(groups, root, target)
	if len(steps) == 0 && strategy == "auto" {
		if legacySteps := resolveSelectionStepsForGroup(groups, root, legacyAutoTarget); len(legacySteps) > 0 {
			target = legacyAutoTarget
			steps = legacySteps
		}
	}
	// A subscription may not have YouYu's named strategy groups. Preserve
	// its selection, but still attach GLOBAL to that selector.
	if len(steps) == 0 && strategy != "direct" {
		steps = defaultSelection(groups, root)
	} else if group := groups[target]; group.automatic() && group.Fixed != "" {
		steps = append([]selectionStep{{group: target}}, steps...)
	}
	if root != "GLOBAL" && slices.Contains(groups["GLOBAL"].All, root) {
		steps = append(steps, selectionStep{group: "GLOBAL", name: root})
	}
	_, _, err = m.updateSelection(ctx, groups, steps, "", undo)
	return err
}

// Reuse a recent success and expand the search in small groups. Explicit
// latency tests always bypass the freshness window.
const autoDelayAge = time.Minute

func (m *MihomoProcess) chooseAutomatic(ctx context.Context, policy NodeSelectionPolicy, avoid map[string]bool) (name, notice string, err error) {
	nodes, err := m.ListNodes(ctx)
	if err != nil {
		return "", "", err
	}
	var preferred, others []ProxyNode
	for _, node := range nodes {
		if avoid[node.Name] || policy.excluded[node.Name] || policy.favorites != nil && !policy.favorites[node.Name] {
			continue
		}
		if IsNodeInPreferredRegion(node.Name, policy.PreferredRegion) {
			preferred = append(preferred, node)
		} else if policy.RegionFallback == "global" {
			others = append(others, node)
		}
	}
	if len(preferred)+len(others) == 0 && policy.favorites != nil {
		return "", "", errors.New("没有可用的收藏节点")
	}
	required := strings.ToUpper(policy.PreferredRegion)
	label := regionDisplayNames[required]
	strict := policy.RegionFallback == "strict" && label != ""
	for len(preferred) > 0 {
		name, err = m.chooseFrom(ctx, preferred, policy)
		if err != nil {
			return "", "", err
		}
		if name == "" {
			break
		}
		if !strict {
			return name, "", nil
		}
		region, e := m.exitRegion(ctx, name)
		if e != nil {
			if ctx.Err() != nil || errors.Is(e, context.Canceled) || errors.Is(e, context.DeadlineExceeded) {
				return "", "", e
			}
			preferred = slices.DeleteFunc(preferred, func(n ProxyNode) bool { return n.Name == name })
			continue
		}
		if region == required {
			return name, "", nil
		}
		preferred = slices.DeleteFunc(preferred, func(n ProxyNode) bool { return n.Name == name })
	}
	if strict {
		return "", "", errors.New("没有可用的" + label + "节点")
	}
	name, err = m.chooseFrom(ctx, others, policy)
	if err != nil {
		return "", "", err
	}
	if name == "" {
		return "", "", errors.New("没有可用节点")
	}
	if label != "" {
		notice = label + "节点不可用，已切换到其他地区"
	}
	return name, notice, nil
}

// Only an explicitly strict policy needs an exit check. Use the nominated
// outbound before changing any selector. A location belongs to one sample.
func (m *MihomoProcess) exitRegion(ctx context.Context, name string) (string, error) {
	m.cacheMu.Lock()
	sample, provider, generation := m.delayCache[name], m.providerCache[name], m.generation
	m.cacheMu.Unlock()
	if sample.region != "" && sample.checkedAt >= time.Now().Add(-autoDelayAge).UnixNano() {
		return sample.region, nil
	}
	var result struct{ Region string }
	err := m.ctrlRequest(ctx, http.MethodPost, proxyResource(name, provider)+"/region", nil, &result)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || len(result.Region) != 2 {
		return "", errors.New("无法确认节点出口地区")
	}
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.generation != generation || m.delayCache[name].checkedAt != sample.checkedAt {
		return "", context.Canceled
	}
	sample.region = result.Region
	m.delayCache[name] = sample
	m.nodeRevision++
	return sample.region, nil
}

func (m *MihomoProcess) chooseFrom(ctx context.Context, nodes []ProxyNode, policy NodeSelectionPolicy) (string, error) {
	if len(nodes) == 0 {
		return "", nil
	}
	if !policy.passive {
		if best := m.pickBest(nodes, policy, false); best != "" {
			return best, nil
		}
	}
	policy.order(nodes)
	scoped, generation, release := m.probeSession(ctx)
	defer release()
	targets, timeoutMs := m.delayTestConfig()
	var fallback string
	for turn := range targets {
		for batch := range slices.Chunk(nodes, delayTestConcurrency) {
			if err := scoped.Err(); err != nil {
				return "", err
			}
			tested, confirmed, secondTargetDown := m.autoBatch(scoped, generation, batch, turn, targets, timeoutMs)
			if err := scoped.Err(); err != nil {
				return "", err
			}
			best := m.pickBest(tested, policy, !confirmed)
			if best == "" {
				continue
			}
			if confirmed || secondTargetDown {
				return best, nil
			}
			if fallback == "" && !policy.passive {
				fallback = best
			}
		}
		if fallback != "" {
			return fallback, nil
		}
	}
	return fallback, nil
}

const autoBatchConfirmLimit = 3

type autoCandidate struct {
	name        string
	ms          int
	targetIndex int
}

// Spread the first pass across endpoints, then run a lightweight confirmation
// pass on the fastest passing candidates to reject intermittent TLS timeouts
// that succeeded only by chance on one endpoint.
func (m *MihomoProcess) autoBatch(parent context.Context, generation uint64, batch []ProxyNode, turn int, targets []string, timeoutMs int) (tested []ProxyNode, confirmedAny bool, secondTargetDown bool) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	done := make(chan autoCandidate, len(batch))
	for i, node := range batch {
		index := (i + turn) % len(targets)
		go func() {
			delay, _ := m.measureDelay(ctx, generation, node.Name, timeoutMs, targets[index:index+1], true)
			cand := autoCandidate{name: node.Name, targetIndex: index}
			if delay != nil {
				cand.ms = *delay
				m.cacheMu.Lock()
				if generation == m.generation {
					d := m.delayCache[node.Name]
					d.provisional = true
					m.delayCache[node.Name] = d
				}
				m.cacheMu.Unlock()
			}
			done <- cand
		}()
	}
	var grace *time.Timer
	passed := make([]autoCandidate, 0, len(batch))
	for range batch {
		cand := <-done
		if cand.ms > 0 {
			passed = append(passed, cand)
			if grace == nil {
				grace = time.AfterFunc(80*time.Millisecond, cancel)
				defer grace.Stop()
			}
		}
	}
	if len(passed) == 0 || parent.Err() != nil {
		return nil, false, false
	}
	// A canceled request can leave a previous success in the cache.
	// Only this round's successful probes can qualify for a switch.
	for _, node := range batch {
		if slices.ContainsFunc(passed, func(c autoCandidate) bool { return c.name == node.Name }) {
			tested = append(tested, node)
		}
	}
	slices.SortStableFunc(passed, func(a, b autoCandidate) int { return a.ms - b.ms })
	if len(passed) > autoBatchConfirmLimit {
		passed = passed[:autoBatchConfirmLimit]
	}

	confirmBudget := time.Duration(min(timeoutMs, max(500, passed[0].ms*4))) * time.Millisecond
	confirmCtx, confirmCancel := context.WithTimeout(parent, confirmBudget)
	defer confirmCancel()
	type confirmOutcome struct {
		name      string
		targetIdx int
		ok        bool
		err       error
	}
	outcomes := make(chan confirmOutcome, len(passed))
	for _, cand := range passed {
		nextIdx := cand.targetIndex
		if len(targets) > 1 {
			nextIdx = (cand.targetIndex + 1) % len(targets)
		}
		go func() {
			ok, err := m.confirmNodeDelay(confirmCtx, generation, cand.name, timeoutMs, targets[nextIdx])
			outcomes <- confirmOutcome{name: cand.name, targetIdx: nextIdx, ok: ok, err: err}
		}()
	}
	var confirmGrace *time.Timer
	failedTargets := make(map[int]int)
	for range passed {
		out := <-outcomes
		if out.err != nil {
			// Obsolete or busy probes say nothing about the target's availability.
			tested = slices.DeleteFunc(tested, func(n ProxyNode) bool { return n.Name == out.name })
			continue
		}
		if out.ok {
			confirmedAny = true
			if confirmGrace == nil {
				confirmGrace = time.AfterFunc(80*time.Millisecond, confirmCancel)
				defer confirmGrace.Stop()
			}
		} else {
			failedTargets[out.targetIdx]++
		}
	}
	if !confirmedAny && len(targets) > 1 && len(failedTargets) == 1 {
		for _, count := range failedTargets {
			secondTargetDown = count >= 2
		}
	}
	return tested, confirmedAny, secondTargetDown
}

// Only the active automatic choice can commit. The lifecycle lock is
// released for all network probes so stop, manual selection and configuration
// replacement can cancel the old work immediately.
func (s *Service) cancelAutomatic() {
	s.opsMu.Lock()
	cancel := s.autoCancel
	s.autoCancel = nil
	s.opsMu.Unlock()
	if cancel != nil {
		(*cancel)()
	}
}

func (s *Service) hasAutoCancel() bool {
	s.opsMu.Lock()
	active := s.autoCancel != nil
	s.opsMu.Unlock()
	return active
}

func (s *Service) selectAutomatic(parent context.Context) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.cancelAutomatic()
	if err := parent.Err(); err != nil {
		return AppSnapshot{}, err
	}
	if !s.isRunning() {
		if err := s.startCandidateLocked(parent, startupSubscription, nil, true); err != nil {
			return AppSnapshot{}, err
		}
	}
	return s.runAutomaticLocked(parent, automaticChoice{})
}

type automaticChoice struct {
	failed   string
	jitter   bool
	download string
	avoid    map[string]bool
}

// The lifecycle lock is temporarily released for the network part only.
// Both explicit and passive choices must still own the same operation,
// subscription and policy when they reacquire it.
func (s *Service) runAutomaticLocked(parent context.Context, choice automaticChoice) (_ AppSnapshot, finalErr error) {
	failed := choice.failed
	st, readErr := s.settings.Read()
	if readErr != nil {
		return AppSnapshot{}, readErr
	}
	policy := s.selectionPolicy(st)
	policy.passive = failed != "" || choice.download != ""
	trace := s.traceSelection(choice, policy)
	defer func() {
		if finalErr != nil && !errors.Is(finalErr, context.Canceled) && !errors.Is(finalErr, errDelayBusy) {
			trace("恢复", "", "未能切换，已保留当前线路")
		}
	}()
	scoped, generation, release := s.mihomo.probeSession(parent)
	defer release()
	ctx, cancel := context.WithCancel(scoped)
	defer cancel()
	s.opsMu.Lock()
	if s.hasNodeTestsOpsLocked() {
		s.opsMu.Unlock()
		return AppSnapshot{}, errDelayBusy
	}
	s.autoCancel = &cancel
	s.opsMu.Unlock()

	var name, notice string
	var err error
	var reachable *int
	s.withoutLifecycleLock(func() {
		if failed != "" {
			// One failing endpoint cannot establish a route outage.
			targets, timeout := s.mihomo.delayTestConfig()
			if len(targets) == 1 {
				s.mihomo.cacheMu.Lock()
				if len(s.mihomo.customDelayTargets) > 0 {
					targets = slices.Clone(s.mihomo.customDelayTargets)
				} else {
					targets = slices.Clone(delayTargets)
				}
				s.mihomo.cacheMu.Unlock()
			}
			reachable, err = s.mihomo.measureDelay(ctx, generation, failed, timeout, targets, true)
			if err == nil {
				if reachable != nil {
					trace("复测", failed, "当前出口复测通过，保留原线路")
				} else {
					trace("复测", failed, "当前出口复测失败，查找其他节点")
				}
			}
		}
		if choice.download != "" {
			err = s.mihomo.limitReleaseCandidates(ctx, choice.download, choice.avoid)
		}
		if reachable == nil && err == nil {
			name, notice, err = s.mihomo.chooseAutomatic(ctx, policy, choice.avoid)
		}
	})
	s.opsMu.Lock()
	owned := s.autoCancel == &cancel
	if owned {
		s.autoCancel = nil
	}
	s.opsMu.Unlock()
	if !owned {
		return AppSnapshot{}, context.Canceled
	}
	if ctx.Err() != nil {
		return AppSnapshot{}, ctx.Err()
	}
	s.mihomo.cacheMu.Lock()
	current := generation == s.mihomo.generation
	s.mihomo.cacheMu.Unlock()
	if !current || !s.isRunning() || s.closing.Load() {
		return AppSnapshot{}, context.Canceled
	}
	if err != nil {
		return AppSnapshot{}, err
	}
	if reachable != nil {
		return AppSnapshot{}, nil
	}
	settings, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	if settings.AutoFavoritesOnly && !slices.Contains(settings.FavoriteNodes, name) {
		return AppSnapshot{}, context.Canceled
	}
	trace("选点", name, "已根据近期连接和探测结果选择出口")
	if choice.download != "" {
		if err := s.mihomo.switchRelease(ctx, choice.download, name); err != nil {
			return AppSnapshot{}, err
		}
		trace("恢复", name, "后续 GitHub 下载已换用其他节点")
		s.tests.reset(false)
		s.notifyDesktop()
		return AppSnapshot{}, nil
	}
	var groups map[string]mihomoProxyItem
	var changed bool
	if settings.AutoFavoritesOnly && settings.Strategy != "auto" {
		next := settings
		next.Strategy, next.SelectedNode = "auto", name
		// Rebuilding the protected group retires the old probe generation.
		ctx = parent
		err = s.replaceFavoritePolicyLocked(ctx, settings, next, func(current string) error {
			if current != name {
				return errNoFavorite
			}
			var saveErr error
			settings, saveErr = s.saveNodeChoice("auto", name, true)
			return saveErr
		})
		if err == nil {
			s.clearNetworkOverview()
		}
	} else {
		groups, changed, err = s.switchNodeLocked(ctx, &settings, name, "auto", failed)
	}
	if err != nil {
		return AppSnapshot{}, err
	}
	if failed == "" || settings.AutoFavoritesOnly {
		s.notifySettingsChanged(settings)
	}
	if failed != "" {
		if changed {
			s.mihomo.markFailed(generation, failed)
			trace("恢复", name, "节点连接失败，已核实新线路生效")
			s.notifyDesktop()
		}
		return AppSnapshot{}, nil
	}
	result, err := s.readSnapshot(ctx, groups)
	if err == nil && notice != "" {
		s.selectionNoticeID++
		result.NodeSelectionNotice = &NodeSelectionNotice{ID: s.selectionNoticeID, Message: notice}
	}
	return result, err
}

// Prefer the subscription's automatic group. For a selector-only subscription
// the app chooses the leaf and still remembers automatic user intent.
func (m *MihomoProcess) applyAutomatic(ctx context.Context, name, failed string, favoritesOnly bool, sample selectionSample, undo *rollbackStack) (map[string]mihomoProxyItem, bool, error) {
	groups, root, err := m.selectionGroups(ctx, sample)
	if err != nil {
		return nil, false, err
	}
	if failed != "" {
		current, _ := findCurrentSelector(groups)
		if resolveCurrentNode(groups, current) != failed {
			return nil, false, context.Canceled
		}
	}
	if favoritesOnly {
		steps, err := favoriteSteps(groups, name)
		if err != nil {
			return nil, false, errNoFavorite
		}
		return m.updateSelection(ctx, groups, steps, name, undo)
	}
	var steps []selectionStep
	for _, auto := range []string{StrategyTargets["auto"], legacyAutoTarget} {
		via := resolveSelectionStepsForGroup(groups, root, auto)
		cand := resolveSelectionStepsForGroup(groups, auto, name)
		if len(cand) > 0 && (root == auto || len(via) > 0) {
			steps = append(cand, via...)
			if root != "GLOBAL" && slices.Contains(groups["GLOBAL"].All, root) {
				steps = append(steps, selectionStep{group: "GLOBAL", name: root})
			}
			break
		}
	}
	if len(steps) == 0 {
		steps, err = nodeSelectionSteps(groups, root, name)
		if err != nil {
			return nil, false, err
		}
	}
	return m.updateSelection(ctx, groups, steps, name, undo)
}
