package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestP37PublicImports(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("test must run in module root: %v", err)
	}
	modBytes, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	mod := string(modBytes)
	lines := strings.Split(strings.ReplaceAll(mod, "\r\n", "\n"), "\n")
	haveModule, haveGo, haveRequire, haveReplace := false, false, false, false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		switch {
		case line == "module example.org/loganalyzer":
			haveModule = true
		case line == "go 1.26.0":
			haveGo = true
		case strings.HasPrefix(line, "require github.com/soldors/winui "):
			haveRequire = true
		case line == "replace github.com/soldors/winui => ../../framework/winui":
			haveReplace = true
		case strings.Contains(line, "replace") && strings.Contains(line, "=>"):
			target := strings.TrimSpace(strings.SplitN(line, "=>", 2)[1])
			if filepath.IsAbs(target) || strings.Contains(target, ":") {
				t.Errorf("go.mod replace must be relative, got %q", line)
			}
		}
	}
	if !haveModule || !haveGo || !haveRequire || !haveReplace {
		t.Fatalf("go.mod contract missing: module=%v go=%v require=%v replace=%v\n%s", haveModule, haveGo, haveRequire, haveReplace, mod)
	}
	if !strings.Contains(mod, "golang.org/x/sys v0.50.0 // indirect") {
		t.Errorf("go.mod must retain the indirect x/sys requirement\n%s", mod)
	}
	sumBytes, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatalf("go.sum missing: %v", err)
	}
	if !strings.Contains(string(sumBytes), "golang.org/x/sys v0.50.0") {
		t.Error("go.sum does not record golang.org/x/sys v0.50.0")
	}
	for _, dir := range []string{root, filepath.Dir(root), filepath.Dir(filepath.Dir(root)), filepath.Dir(filepath.Dir(filepath.Dir(root)))} {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			t.Errorf("go.work must not be used (found under %s)", dir)
		}
	}
	allowedWinUI := map[string]bool{
		"github.com/soldors/winui/gfx":    true,
		"github.com/soldors/winui/host":   true,
		"github.com/soldors/winui/widget": true,
	}
	seen := map[string]bool{}
	prodFiles := 0
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		if strings.ToLower(name) != name {
			t.Errorf("Go file name must be lowercase: %s", path)
		}
		if strings.HasSuffix(name, "_test.go") {
			return nil
		}
		prodFiles++
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for _, spec := range f.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Errorf("%s: bad import literal %s", rel, spec.Path.Value)
				continue
			}
			seen[imp] = true
			if imp == "C" {
				t.Errorf("%s: cgo import is forbidden", rel)
				continue
			}
			if imp == "example.org/loganalyzer" || strings.HasPrefix(imp, "example.org/loganalyzer/") {
				continue
			}
			if allowedWinUI[imp] {
				continue
			}
			if first, _, _ := strings.Cut(imp, "/"); !strings.Contains(first, ".") && !strings.HasPrefix(imp, "/") {
				continue // standard library package
			}
			t.Errorf("%s: production import %q is outside the public whitelist", rel, imp)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if prodFiles == 0 {
		t.Fatal("no production Go files found")
	}
	for _, need := range []string{
		"github.com/soldors/winui/gfx",
		"github.com/soldors/winui/host",
		"github.com/soldors/winui/widget",
		"example.org/loganalyzer/internal/logdata",
		"example.org/loganalyzer/internal/settings",
	} {
		if !seen[need] {
			t.Errorf("expected production import %q not found", need)
		}
	}
	for imp := range seen {
		lower := strings.ToLower(imp)
		for _, forbidden := range []string{"opstool", "xcgui", "uitest", "x/sys", "internal/win32", "/internal/"} {
			if forbidden == "/internal/" {
				if strings.HasPrefix(imp, "github.com/soldors/winui/internal/") {
					t.Errorf("framework private import is forbidden: %s", imp)
				}
				continue
			}
			if forbidden == "x/sys" && strings.HasPrefix(imp, "golang.org/x/sys") {
				t.Errorf("direct x/sys import is forbidden in production: %s", imp)
			}
			if forbidden == "internal/win32" && strings.Contains(lower, forbidden) {
				t.Errorf("private win32 import is forbidden: %s", imp)
			}
			if forbidden == "uitest" && strings.Contains(lower, "uitest") {
				t.Errorf("uitest import is forbidden in production: %s", imp)
			}
			if (forbidden == "opstool" || forbidden == "xcgui") && strings.Contains(lower, forbidden) {
				t.Errorf("forbidden production dependency %q in %s", forbidden, imp)
			}
		}
		if strings.HasPrefix(imp, "/") || strings.Contains(imp, "\\") {
			t.Errorf("absolute or backslash import path forbidden: %s", imp)
		}
	}
	// Ownership: everything created by this task lives under examples/loganalyzer.
	for _, p := range []string{root, filepath.Dir(root)} {
		if strings.HasSuffix(strings.ToLower(filepath.ToSlash(p)), "/examples/loganalyzer") || filepath.Base(p) == "examples" {
			continue
		}
		t.Errorf("module is not in the expected examples/loganalyzer tree: %s", root)
	}
}
