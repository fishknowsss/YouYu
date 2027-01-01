package biz

import (
	"encoding/json"
	"path/filepath"
)

type NodeViewFilter struct {
	Region    string `json:"region,omitempty"`
	Favorites bool   `json:"favorites,omitempty"`
}
type NodeViewPreferences struct {
	SortByDelay bool                      `json:"sortByDelay,omitempty"`
	Grid        bool                      `json:"grid,omitempty"`
	Filters     map[string]NodeViewFilter `json:"filters,omitempty"`
}

func LoadNodeViewPreferences(dir string) NodeViewPreferences {
	var prefs NodeViewPreferences
	if data, err := regularFile(filepath.Join(dir, "node-view.json"), 64<<10); err == nil {
		if json.Unmarshal(data, &prefs) != nil {
			prefs = NodeViewPreferences{}
		}
	}
	if prefs.Filters == nil {
		prefs.Filters = make(map[string]NodeViewFilter)
	}
	return prefs
}
func (p NodeViewPreferences) Save(dir string) error {
	return writeJSONAtomic(filepath.Join(dir, "node-view.json"), p)
}
