// Run from native/mygo. The compiler's syntax tree keeps comments, quoted
// braces and nested switches out of the window allowlist.
package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

func parse(name string) *ast.File {
	file, err := parser.ParseFile(token.NewFileSet(), "internal/biz/"+name, nil, parser.SkipObjectResolution)
	if err != nil {
		panic(err)
	}
	return file
}

func unquote(value ast.Expr) string {
	s, err := strconv.Unquote(value.(*ast.BasicLit).Value)
	if err != nil {
		panic(err)
	}
	return s
}

func fields() map[string][]string {
	out := map[string][]string{}
	for node := range ast.Preorder(parse("types.go")) {
		spec, ok := node.(*ast.TypeSpec)
		if !ok || !spec.Name.IsExported() {
			continue
		}
		row, ok := spec.Type.(*ast.StructType)
		if !ok {
			continue
		}
		keys := []string{}
		for _, field := range row.Fields.List {
			tag := ""
			if field.Tag != nil {
				tag = reflect.StructTag(unquote(field.Tag)).Get("json")
			}
			name, _, _ := strings.Cut(tag, ",")
			for _, id := range field.Names {
				if !id.IsExported() || tag == "-" {
					continue
				}
				if name == "" {
					keys = append(keys, id.Name)
				} else {
					keys = append(keys, name)
				}
			}
		}
		slices.Sort(keys)
		out[spec.Name.Name] = keys
	}
	return out
}

func guards() map[string]map[string][]string {
	out := map[string]map[string][]string{}
	wanted := map[string]string{"validateWindowArgs": "method", "localField": "k", "validSubscriptionProfileInput": "k", "validUserRuleInput": "k"}
	for _, decl := range parse("window_request.go").Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || wanted[fn.Name.Name] == "" {
			continue
		}
		for node := range ast.Preorder(fn.Body) {
			sw, ok := node.(*ast.SwitchStmt)
			if !ok || !ident(sw.Tag, wanted[fn.Name.Name]) {
				continue
			}
			cases := map[string][]string{}
			for _, stmt := range sw.Body.List {
				clause := stmt.(*ast.CaseClause)
				var values []string
				for node := range ast.Preorder(clause) {
					if call, ok := node.(*ast.CallExpr); ok && ident(call.Fun, "oneOf") {
						for _, value := range call.Args[1:] {
							values = append(values, unquote(value))
						}
					}
				}
				slices.Sort(values)
				for _, expr := range clause.List {
					cases[unquote(expr)] = values
				}
			}
			out[fn.Name.Name] = cases
			break
		}
	}
	return out
}

func ident(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

func main() {
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"fields": fields(), "guards": guards()}); err != nil {
		panic(err)
	}
}
