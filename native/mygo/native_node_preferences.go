// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

// A native-only launch never starts a browser. Import from an already mounted
// main page and leave both its localStorage and existing native choices intact.
func (d *Desktop) importNodeView(w *mygo.Window, dir string) {
	if _, err := os.Lstat(filepath.Join(dir, "node-view.json")); !os.IsNotExist(err) || d.stopping.Load() || !d.isMainWindow(w) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	value, err := w.Page().EvalContext(ctx, `(()=>{
 const store=localStorage, prefix="youyu:node-group:", groups=Object.create(null)
 for(let i=0,n=0;i<Math.min(store.length,512)&&n<100;i++){
   const k=store.key(i)
   if(!k?.startsWith(prefix)||k.length>prefix.length+128)continue
   const v=store.getItem(k)
   if(v&&v.length<=64){groups[k.slice(prefix.length)]=v;n++}
 }
 return JSON.stringify({delay:store.getItem("youyu:mac:node-sort")==="delay",grid:store.getItem("youyu:node-layout")==="grid",groups})
 })()`)
	if err != nil || d.stopping.Load() || !d.isMainWindow(w) {
		return
	}
	raw, ok := value.(string)
	if !ok {
		return
	}
	importStoredView(dir, raw)
}

func importStoredView(dir, raw string) {
	var legacy struct {
		Delay, Grid bool
		Groups      map[string]string
	}
	if len(raw) > 64<<10 || json.Unmarshal([]byte(raw), &legacy) != nil || len(legacy.Groups) > 100 {
		return
	}
	p := biz.NodeViewPreferences{Grid: legacy.Grid, SortByDelay: legacy.Delay, Filters: make(map[string]biz.NodeViewFilter)}
	regions := map[string]bool{"all": true}
	for _, g := range biz.RegionGroups() {
		regions[g.Key] = true
	}
	for key, group := range legacy.Groups {
		region, fav := strings.CutPrefix(group, "favorites:")
		if len(key) > 128 || !regions[region] || region == "all" && !fav {
			continue
		}
		if region == "all" {
			region = ""
		}
		if key == "local" {
			key = ""
		}
		p.Filters[key] = biz.NodeViewFilter{Region: region, Favorites: fav}
	}
	if !p.Grid && !p.SortByDelay && len(p.Filters) == 0 {
		return
	}
	// Publish a complete file only if another window has not saved its own.
	tmp, err := os.MkdirTemp(dir, ".node-view-*")
	if err != nil {
		return
	}
	name := filepath.Join(tmp, "node-view.json")
	defer os.Remove(tmp)
	defer os.Remove(name)
	if p.Save(tmp) == nil {
		_ = os.Link(name, filepath.Join(dir, "node-view.json"))
	}
}
