package biz

import (
	"maps"
	"slices"
)

func cloneSubscriptionPreferences(source map[string]SubscriptionPreference) map[string]SubscriptionPreference {
	cloned := maps.Clone(source)
	for id, p := range cloned {
		p.FavoriteNodes = slices.Clone(p.FavoriteNodes)
		cloned[id] = p
	}
	return cloned
}

func equalSubscriptionPreferences(a, b map[string]SubscriptionPreference) bool {
	return maps.EqualFunc(a, b, func(a, b SubscriptionPreference) bool {
		return a.SelectedNode == b.SelectedNode && a.Strategy == b.Strategy && a.AIExit == b.AIExit && a.AINode == b.AINode && slices.Equal(a.FavoriteNodes, b.FavoriteNodes)
	})
}

// The top-level fields always describe the active subscription. Only inactive
// picks are parked in the map, so a legacy profile has one unambiguous owner.
func switchSubscriptionPreferences(before AppSettings, next *AppSettings) {
	oldID, id := before.ActiveSubscriptionID, next.ActiveSubscriptionID
	if oldID != id {
		if oldID != "" {
			if next.SubscriptionPreferences == nil {
				next.SubscriptionPreferences = make(map[string]SubscriptionPreference)
			}
			next.SubscriptionPreferences[oldID] = SubscriptionPreference{SelectedNode: before.SelectedNode, Strategy: before.Strategy, AIExit: before.AIExit, AINode: before.AINode, FavoriteNodes: slices.Clone(before.FavoriteNodes)}
		}
		preference, known := next.SubscriptionPreferences[id]
		if known || oldID != "" || len(before.Subscriptions) > 0 {
			next.Strategy, next.SelectedNode = preference.Strategy, preference.SelectedNode
			next.AIExit, next.AINode = preference.AIExit, preference.AINode
			next.FavoriteNodes = slices.Clone(preference.FavoriteNodes)
		}
	}
	for parked := range next.SubscriptionPreferences {
		if parked == id || !slices.ContainsFunc(next.Subscriptions, func(p SubscriptionProfile) bool { return p.ID == parked }) {
			delete(next.SubscriptionPreferences, parked)
		}
	}
}

func subscriptionChanged(a, b AppSettings) bool {
	return a.ActiveSubscriptionID != b.ActiveSubscriptionID || a.EffectiveSourceFingerprint() != b.EffectiveSourceFingerprint()
}
