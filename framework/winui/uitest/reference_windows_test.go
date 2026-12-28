package uitest

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateReference = flag.Bool("write-public-reference", false, "regenerate docs/REFERENCE.md")

// Record public declarations without function bodies or machine-specific paths.
// This is a review surface for API changes, not a module version tag.
func TestPublicReference(t *testing.T) {
	var out bytes.Buffer
	fmt.Fprintln(&out, "# WinUI 公开声明\n\n由 TestPublicReference 从框架源码生成。用法和资源生命周期见 [API 指南](API.md)。\n\n[gfx](#gfx) · [host](#host) · [widget](#widget)")
	for _, pkg := range []string{"gfx", "host", "widget"} {
		fmt.Fprintf(&out, "\n## %s\n", pkg)
		paths, e := filepath.Glob(filepath.Join("..", pkg, "*.go"))
		if e != nil || len(paths) == 0 {
			t.Fatal(pkg, e)
		}
		for _, p := range paths {
			if strings.HasSuffix(p, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			file, e := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
			if e != nil {
				t.Fatal(e)
			}
			if !ast.FileExports(file) {
				continue
			}
			var code bytes.Buffer
			for _, d := range file.Decls {
				switch a := d.(type) {
				case *ast.FuncDecl:
					if a.Recv != nil {
						typ := a.Recv.List[0].Type
						if ptr, ok := typ.(*ast.StarExpr); ok {
							typ = ptr.X
						}
						if n, ok := typ.(*ast.Ident); ok && !n.IsExported() {
							continue
						}
					}
					a.Body = nil
				case *ast.GenDecl:
					if a.Tok == token.IMPORT {
						continue
					}
				}
				if e := format.Node(&code, fset, d); e != nil {
					t.Fatal(e)
				}
				code.WriteString("\n\n")
			}
			if code.Len() == 0 {
				continue
			}
			name := filepath.Base(p)
			fmt.Fprintf(&out, "\n### [%s](../%s/%s)\n\n~~~go\n%s\n~~~\n", name, pkg, name, bytes.TrimSpace(code.Bytes()))
		}
	}
	path := filepath.Join("..", "docs", "REFERENCE.md")
	if *updateReference {
		if err := os.WriteFile(path, out.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), out.Bytes()) {
		t.Fatal("review API changes, then run go test -count=1 -run '^TestPublicReference$' ./uitest -args -write-public-reference")
	}
}
