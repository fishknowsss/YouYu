package main

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

//go:generate node --import tsx ../../scripts/render-pet-flags.mjs
//go:embed assets/node-flags.json
var petFlagData []byte

var petFlags = sync.OnceValue(func() map[string]*ui.SVG {
	var data map[string]string
	if err := json.Unmarshal(petFlagData, &data); err != nil {
		panic(err)
	}
	flags := make(map[string]*ui.SVG, len(data))
	for code, src := range data {
		flags[code] = ui.MustParseSVG([]byte(src))
	}
	return flags
})

func petRoute(name string) (string, *ui.SVG) {
	flag := petFlags()[biz.MatchNodeRegion(name).Code]
	if flag != nil {
		plain := strings.TrimSpace(strings.Map(func(r rune) rune {
			if r >= 0x1f1e6 && r <= 0x1f1ff {
				return -1
			}
			return r
		}, name))
		if plain != "" {
			name = plain
		}
	}
	return name, flag
}
