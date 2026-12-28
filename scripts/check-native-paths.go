//go:build ignore

// Parse both desktop targets regardless of the host's build tags.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

func literal(x ast.Expr) string {
	if s, ok := ast.Unparen(x).(*ast.BasicLit); ok && s.Kind == token.STRING {
		value, _ := strconv.Unquote(s.Value)
		return value
	}
	return ""
}

func main() {
	files := token.NewFileSet()
	failed := false
	err := filepath.WalkDir(".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && file != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "vendor" || entry.Name() == "testdata") {
			return filepath.SkipDir
		}
		if !entry.Type().IsRegular() || filepath.Ext(file) != ".go" {
			return nil
		}
		src, err := parser.ParseFile(files, file, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		imports := map[string]string{}
		for _, imp := range src.Imports {
			p := literal(imp.Path)
			name := path.Base(p)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			imports[name] = p
		}
		callee := func(x ast.Expr) string {
			call, ok := ast.Unparen(x).(*ast.CallExpr)
			if !ok {
				return ""
			}
			sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
			if !ok {
				return ""
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return ""
			}
			return imports[pkg.Name] + "." + sel.Sel.Name
		}
		for n := range ast.Preorder(src) {
			switch x := n.(type) {
			case *ast.BinaryExpr:
				if x.Op != token.ADD {
					continue
				}
				switch callee(x.X) {
				case ".TempDir", "os.TempDir", "path/filepath.Dir", "path/filepath.Join", "path/filepath.Clean":
					if suffix := literal(x.Y); strings.HasPrefix(suffix, "/") || strings.HasPrefix(suffix, `\`) {
						fmt.Fprintf(os.Stderr, "%s: use filepath.Join for native paths, including test fixtures\n", files.Position(x.Pos()))
						failed = true
					}
				}
			case *ast.CallExpr:
				if callee(x) == "golang.org/x/sys/windows.EnumWindows" && filepath.ToSlash(filepath.Dir(file)) != "internal/winapi" {
					fmt.Fprintf(os.Stderr, "%s: use winapi.EnumWindows to pin callback state during stack growth\n", files.Position(x.Pos()))
					failed = true
				}
				if strings.HasSuffix(file, "_test.go") {
					continue
				}
				i := 0
				switch callee(x) {
				case "os/exec.CommandContext":
					i = 1
				case "os/exec.Command":
				default:
					continue
				}
				if len(x.Args) > i {
					if command := literal(x.Args[i]); command != "" && !strings.ContainsAny(command, `/\`) {
						fmt.Fprintf(os.Stderr, "%s: use a trusted executable path instead of a bare command\n", files.Position(x.Pos()))
						failed = true
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if failed || err != nil {
		os.Exit(1)
	}
}
