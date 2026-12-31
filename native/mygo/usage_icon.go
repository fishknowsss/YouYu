package main

import (
	"encoding/base64"
	"strings"
	"sync"
	"time"
)

type cachedThumb struct {
	data  string
	until time.Time
}

func newUsageIcons() func(string) string {
	var mu sync.Mutex
	entries := make(map[string]cachedThumb)
	return func(name string) string {
		if verifyWindow || name == "" || name == "未识别应用" || len(name) > 256 || strings.ContainsAny(name, "/\\:\x00") || name == "." || name == ".." {
			return ""
		}
		mu.Lock()
		defer mu.Unlock()
		if c, ok := entries[name]; ok && time.Now().Before(c.until) {
			return c.data
		}
		icon := platformUsageIcon(name)
		item := cachedThumb{until: time.Now().Add(time.Minute)}
		if len(icon) > 0 && len(icon) <= 32<<10 {
			item = cachedThumb{data: "data:image/png;base64," + base64.StdEncoding.EncodeToString(icon), until: time.Now().Add(30 * time.Minute)}
		}
		if len(entries) >= 128 {
			clear(entries)
		}
		entries[name] = item
		return item.data
	}
}
