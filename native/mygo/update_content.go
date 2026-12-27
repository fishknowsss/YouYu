package main

import (
	"encoding/json"
	"errors"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/update"
)

// A full-package fallback still has the original offer. Forward only the
// descriptor for the actual file, independent of the other advertised deltas.
func workerMetadata(r update.Release, content *update.ContentDelta) string {
	r.Delta, r.Deltas = nil, nil
	if content != nil {
		r.Deltas = []update.ContentDelta{*content}
	}
	data, _ := json.Marshal(r)
	return string(data)
}

func verifyWorkerMetadata(raw, target, current, key string) (update.Release, *install.Content, error) {
	var r update.Release
	invalid := errors.New("更新信息签名无效")
	if len(raw) > 16<<10 || json.Unmarshal([]byte(raw), &r) != nil || r.Target != target || !bundle.Newer(r.Version, current) {
		return r, nil, invalid
	}
	if len(r.Deltas) == 0 {
		if !r.Authentic(key, target) {
			return r, nil, invalid
		}
		return r, nil, nil
	}
	if len(r.Deltas) != 1 || !r.ValidContent(key, current, r.Deltas[0]) {
		return r, nil, invalid
	}
	p := r.Deltas[0]
	return r, &install.Content{From: p.From, Size: p.ContentSize, SHA256: p.ContentSHA256}, nil
}
