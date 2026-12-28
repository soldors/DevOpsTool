package uitest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Walk the source tree, including inactive GOARCH files. test-winui.ps1 also
// checks the compiled dependency closure for each architecture.
func TestWinUISourceGate(t *testing.T) {
	root := ".."
	scanned := 0
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		scanned++
		for _, problem := range inspectSource(filepath.ToSlash(rel), data) {
			t.Error(problem)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned == 0 {
		t.Fatal("empty WinUI source tree")
	}
	t.Logf("checked %d Go files", scanned)
}

func nameOf(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

// Production imports may only point down the stack. Test files can import
// higher layers for integration fixtures but never the business application.
func layer(p string) int {
	switch p {
	case "internal/win32":
		return 1
	case "gfx":
		return 2
	case "host":
		return 3
	case "widget":
		return 4
	case "uitest":
		return 5
	}
	return 0
}

func inspectSource(path string, src any) []string {
	files := token.NewFileSet()
	f, err := parser.ParseFile(files, path, src, 0)
	if err != nil {
		return []string{err.Error()}
	}
	var failures []string
	fail := func(n ast.Node, why string) {
		failures = append(failures, fmt.Sprintf("%s: %s", files.Position(n.Pos()), why))
	}
	dir := filepath.ToSlash(filepath.Dir(path))
	level := layer(dir)
	example := strings.HasPrefix(dir, "examples/") && f.Name.Name == "main"
	if level == 0 && !example {
		fail(f, "package outside v0.1 boundary: "+dir)
	}
	test := strings.HasSuffix(path, "_test.go")
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if local, ok := strings.CutPrefix(p, "github.com/soldors/winui/"); ok {
			if example && (local == "internal/win32" || local == "uitest") {
				fail(imp, "example must use public runtime packages "+p)
			} else if layer(local) == 0 || (!example && !test && layer(local) >= level) {
				fail(imp, "invalid layer dependency "+p)
			}
			continue
		}
		if !example && p == "golang.org/x/sys/windows" {
			continue
		}
		if p == "C" || strings.HasPrefix(p, "opstool/") || strings.Contains(strings.SplitN(p, "/", 2)[0], ".") {
			fail(imp, "external or application dependency "+p)
		}
	}
	if test {
		return failures
	}
	palette := path == "gfx/theme_windows.go"
	checkWeight := func(expr ast.Expr) {
		if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.INT {
			if v, err := strconv.ParseInt(lit.Value, 0, 64); err == nil && v != 400 && v != 700 {
				fail(lit, "font weight must be 400 or 700")
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch e := n.(type) {
		case *ast.BasicLit:
			if e.Kind == token.STRING {
				s, _ := strconv.Unquote(e.Value)
				switch s {
				case "RoundRect", "Ellipse", "CreateCaret", "MessageBoxW", "MessageBoxA":
					fail(e, "forbidden Win32 primitive "+s)
				}
			}
			raw := strings.ReplaceAll(strings.ToLower(e.Value), "_", "")
			// SRCCOPY is a raster operation, not an RGB token.
			if path == "internal/win32/bitmap_windows.go" && raw == "0x00cc0020" {
				break
			}
			if !palette && e.Kind == token.INT && strings.HasPrefix(raw, "0x") && (len(raw) == 8 || len(raw) == 10) {
				fail(e, "raw color outside theme")
			}
		case *ast.KeyValueExpr:
			if strings.EqualFold(nameOf(e.Key), "weight") || strings.EqualFold(nameOf(e.Key), "lfWeight") {
				checkWeight(e.Value)
			}
		case *ast.ValueSpec:
			for i, id := range e.Names {
				if i < len(e.Values) && strings.HasSuffix(strings.ToLower(id.Name), "weight") {
					checkWeight(e.Values[i])
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range e.Lhs {
				if i < len(e.Rhs) && strings.HasSuffix(strings.ToLower(nameOf(lhs)), "weight") {
					checkWeight(e.Rhs[i])
				}
			}
		case *ast.CallExpr:
			switch nameOf(e.Fun) {
			case "RGB", "rgb", "Color":
				if !palette && len(e.Args) > 0 {
					if _, ok := e.Args[0].(*ast.BasicLit); ok {
						fail(e, "literal color outside theme")
					}
				}
			case "RoundRect", "Ellipse", "CreateCaret", "MessageBoxW", "MessageBoxA":
				fail(e, "forbidden Win32 primitive")
			case "CreateFontW":
				if len(e.Args) > 4 {
					checkWeight(e.Args[4])
				}
			}
		}
		return true
	})
	return failures
}

func TestSourceGateRejectsRegressions(t *testing.T) {
	for _, bad := range []string{
		"import \"opstool/cmd/opstool\"",
		"import \"github.com/soldors/winui/uitest\"",
		"import \"github.com/twgh/xcgui/wapi\"",
		"var _ = p.NewProc(\"RoundRect\")",
		"var _ = Font{Weight: 500}",
		"func f(){ p.lfWeight = 600 }",
		"var _ = gfx.RGB(1,2,3)",
		"var _ = 0x112233",
	} {
		if len(inspectSource("widget/example_windows_386.go", "package widget\n"+bad)) == 0 {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, src := range []string{
		"package extra",
		"package main\nimport \"github.com/soldors/winui/internal/win32\"",
		"package main\nimport \"github.com/soldors/winui/uitest\"",
		"package main\nimport \"golang.org/x/sys/windows\"",
	} {
		if len(inspectSource("examples/bad/main_windows.go", src)) == 0 {
			t.Errorf("accepted example %s", src)
		}
	}
	if len(inspectSource("gfx/extra/nested.go", "package extra")) == 0 {
		t.Fatal("accepted a sixth package")
	}
	if errs := inspectSource("gfx/theme_windows.go", "package gfx\nconst c Color = 0x112233"); len(errs) > 0 {
		t.Fatal(errs)
	}
}
