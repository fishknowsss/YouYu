package bundle

import (
	"path"
	"regexp"
	"strings"
)

// Windows packages use a single entry script, stylesheet and copy of each
// asset. A broad extension match used for authenticated *incoming* archives
// would also match a user's own scripts, pictures and licence files on disk.
var windowsAsset = regexp.MustCompile("^web/assets/(index|style|main-spritesheet|extra-spritesheet|youyu-icon|InterVariable|YouYuSansSC)-[a-zA-Z0-9_-]{8}\\.(js|css|webp|png|woff2)$")

// WindowsRemovalFilter accepts only known paths and at most one file of each
// generated kind. Missing files are allowed when retiring a damaged install.
func WindowsRemovalFilter() func(string, bool) bool {
	known := required(Windows)
	for _, name := range []string{"Go", "mygo", "purego", "image", "net", "sys", "text", "yaml.v3", "Liquid-Glass-UI"} {
		known["resources/"+name+"-LICENSE.txt"] = true
	}
	assets := map[string]string{
		"index": "js", "style": "css", "main-spritesheet": "webp", "extra-spritesheet": "webp",
		"youyu-icon": "png", "InterVariable": "woff2", "YouYuSansSC": "woff2",
	}
	return func(name string, directory bool) bool {
		if !validName(name) {
			return false
		}
		if directory {
			return name == "resources" || name == "resources/web" || name == "resources/web/assets"
		}
		if known[name] || shellMetadata(Windows, path.Base(name)) {
			return true
		}
		rel, ok := strings.CutPrefix(name, "resources/")
		if !ok {
			return false
		}
		m := windowsAsset.FindStringSubmatch(rel)
		if m == nil || assets[m[1]] != m[2] {
			return false
		}
		delete(assets, m[1])
		return true
	}
}
