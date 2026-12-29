// Emit real client configurations without starting the core or fetching rules.
package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func main() {
	// A duplicate definition would disappear in the generated provider map.
	file, err := parser.ParseFile(token.NewFileSet(), "internal/biz/mihomo_rules.go", nil, parser.SkipObjectResolution)
	if err != nil {
		panic(err)
	}
	count := 0
	for node := range ast.Preorder(file) {
		if spec, ok := node.(*ast.ValueSpec); ok && spec.Names[0].Name == "ruleSetDefs" {
			count = len(spec.Values[0].(*ast.CompositeLit).Elts)
		}
	}
	in := biz.MihomoConfigInput{RuleProfile: "ruleset", SubscriptionConfigText: "proxies: [{name: sample, type: direct}]"}
	render := func() json.RawMessage {
		data, err := biz.BuildMihomoConfig(in)
		if err != nil {
			panic(err)
		}
		return json.RawMessage(data)
	}
	plain := render()
	in.AdBlockEnabled = true
	edge := render()
	in.RuleFallbackNames = map[string]bool{}
	for _, name := range os.Args[1:] {
		in.RuleFallbackNames[name] = true
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"count": count, "plain": plain, "edge": edge, "fallback": render()}); err != nil {
		panic(err)
	}
}
