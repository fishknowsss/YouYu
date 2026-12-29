package biz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"
)

type switchConnection struct {
	ID     string
	Chains []string
}

type routeSwitch struct {
	before    map[string]mihomoProxyItem
	sessions  []switchConnection
	immediate bool
}

// Take the inventory before the first PUT. Never retry by reading the live
// list after commit: those connections may already use the replacement route.
func (s *Service) beforeSwitch(ctx context.Context, target string, immediate bool) (*routeSwitch, selectionSample) {
	change := &routeSwitch{immediate: immediate}
	sample := s.tracker.beforeNodeChange(target)
	return change, func(order uint64, groups map[string]mihomoProxyItem, stats *RuntimeStats) {
		change.before = groups
		sample(order, groups, stats)
		if !immediate || stats != nil && stats.ActiveConnections == 0 {
			return
		}
		var snap struct {
			TotalCount  int
			Connections []switchConnection
		}
		err := s.mihomo.ctrlRequest(ctx, http.MethodGet, "/connections/desktop?switch=1", nil, &snap)
		if err != nil || snap.Connections == nil || len(snap.Connections) != snap.TotalCount {
			if ctx.Err() == nil {
				s.logs.Append("未能核实切换前的连接，已保留现有连接")
			}
			return
		}
		change.sessions = snap.Connections
	}
}

func (s *Service) saveNodeChoice(strategy, name string, remember bool) (AppSettings, error) {
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()
	return s.settings.Update(AppSettingsInput{
		Strategy:     &strategy,
		SelectedNode: NullableString{Set: true, Valid: remember, Value: name},
	})
}

func (s *Service) switchNodeLocked(ctx context.Context, settings *AppSettings, name, strategy, failed string) (groups map[string]mihomoProxyItem, changed bool, err error) {
	recovery := failed != ""
	change, sample := s.beforeSwitch(ctx, name, !recovery && settings.CloseConnectionsOnNodeSwitch)
	s.mihomo.beginSwitch(false)
	defer s.mihomo.endSwitch()
	var undo rollbackStack
	previous := settings.Strategy
	if strategy == "manual" {
		groups, changed, err = s.mihomo.selectNode(ctx, name, sample, &undo)
	} else {
		groups, changed, err = s.mihomo.applyAutomatic(ctx, name, failed, settings.AutoFavoritesOnly, sample, &undo)
	}
	if err == nil && (!recovery || settings.AutoFavoritesOnly) {
		*settings, err = s.saveNodeChoice(strategy, name, strategy == "manual" || settings.AutoFavoritesOnly)
	}
	if err != nil {
		return nil, false, undo.revert(err, 3*time.Second)
	}
	s.finishSwitch(ctx, change, groups, name, changed, recovery, *settings)
	if !changed && previous != strategy {
		s.tests.reset(false)
	}
	return groups, changed, nil
}

func routeLeaf(groups map[string]mihomoProxyItem, group string) string {
	return followSelection(group, len(groups), func(name string) (string, bool) {
		item, ok := groups[name]
		return item.Now, ok
	})
}

func (change *routeSwitch) affectedIDs(after map[string]mihomoProxyItem) []string {
	if len(change.sessions) == 0 || len(after) == 0 {
		return nil
	}
	root, _, _ := findSelector(change.before)
	changed := make(map[string]string)
	for _, name := range []string{root, "GLOBAL", "Final", aiGroupName, aiSelectorAlias, mediaSelector} {
		from, to := routeLeaf(change.before, name), routeLeaf(after, name)
		if from != "" && to != "" && from != to {
			changed[name] = to
		}
	}
	var ids []string
	for _, conn := range change.sessions {
		if len(conn.Chains) < 2 || isDirectOrBuiltInChain(conn.Chains) || !connectionIDPattern.MatchString(conn.ID) || conn.ID == "." || conn.ID == ".." {
			continue
		}
		// A service can stop following the main selector but stay on the same
		// physical exit. An independent rule using the old leaf also stays up.
		if routeLeaf(after, conn.Chains[len(conn.Chains)-1]) == conn.Chains[0] {
			continue
		}
		if slices.ContainsFunc(conn.Chains[1:], func(name string) bool {
			return changed[name] != "" && changed[name] != conn.Chains[0]
		}) {
			ids = append(ids, conn.ID)
		}
	}
	return ids
}

func (m *MihomoProcess) closeSwitchIDs(ctx context.Context, ids []string) error {
	if len(ids) > 1 {
		var reply struct{ Closed *int }
		decode := func(data []byte, _ http.Header) error {
			if len(data) == 0 {
				return nil
			}
			return json.Unmarshal(data, &reply)
		}
		err := m.ctrlRequest(ctx, http.MethodDelete, "/connections/group?ids=1", ids, decode)
		if err == nil && reply.Closed != nil {
			return nil
		}
		if err != nil && !errors.Is(err, controllerStatus(http.StatusBadRequest)) && !errors.Is(err, controllerStatus(http.StatusMethodNotAllowed)) && !errors.Is(err, controllerStatus(http.StatusNotFound)) {
			return err
		}
	}
	for _, id := range ids {
		if err := m.CloseConnection(ctx, id); err != nil && !errors.Is(err, controllerStatus(http.StatusNotFound)) {
			return err
		}
	}
	return nil
}

// A failed auxiliary sync cannot undo a committed choice. The next background
// sample checks it again, even if the main node has not changed.
func (s *Service) finishSwitch(ctx context.Context, change *routeSwitch, groups map[string]mihomoProxyItem, node string, changed, recovery bool, settings AppSettings) {
	if groups == nil {
		var err error
		groups, err = s.mihomo.selectedGroups(ctx, change.before, nil)
		if err != nil {
			s.clearNetworkOverview()
			s.recordBackgroundLog("核实新线路", err)
			return
		}
	}
	routesChanged, err := s.mihomo.syncServiceRoutes(ctx, groups, node, settings)
	if err != nil && ctx.Err() == nil {
		s.recordBackgroundLog("同步分流出口", err)
	}
	if !changed && !routesChanged {
		return
	}
	s.clearNetworkOverview()
	s.finishSwitchConnections(ctx, change, groups, recovery)
}

func (s *Service) finishSwitchConnections(ctx context.Context, change *routeSwitch, groups map[string]mihomoProxyItem, recovery bool) {
	if change.immediate {
		if err := s.mihomo.closeSwitchIDs(ctx, change.affectedIDs(groups)); err != nil && ctx.Err() == nil {
			s.recordBackgroundLog("断开旧线路连接", err)
		}
	}
	if change.immediate || recovery {
		if err := s.mihomo.FlushDNSCache(ctx); err != nil && ctx.Err() == nil {
			s.recordBackgroundLog("刷新域名缓存", err)
		}
	}
}
