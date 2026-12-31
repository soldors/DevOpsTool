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
	"slices"
	"strings"
	"testing"
)

var (
	beforeRef = flag.String("winui-before", "../docs/REFERENCE.md", "baseline public declarations")
	afterRef  = flag.String("winui-after", "../docs/REFERENCE.md", "candidate public declarations")
)

type publicDecls map[string]string

// Compare the Go declarations themselves, independent of the Markdown file
// headers, line numbers, comments and receiver variable names.
func readDecls(src string) (publicDecls, error) {
	out := publicDecls{}
	var pkg string
	var code strings.Builder
	inBlock := false
	for _, line := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		switch {
		case !inBlock && strings.HasPrefix(line, "## "):
			pkg = strings.TrimSpace(line[3:])
		case !inBlock && line == "~~~go":
			code.Reset()
			fmt.Fprintf(&code, "package %s\n", pkg)
			inBlock = true
		case inBlock && line == "~~~":
			inBlock = false
			f, err := parser.ParseFile(token.NewFileSet(), "", code.String(), parser.SkipObjectResolution)
			if err != nil {
				return nil, err
			}
			if err = out.collect(pkg+".", f); err != nil {
				return nil, err
			}
		case inBlock:
			code.WriteString(line + "\n")
		}
	}
	if inBlock || len(out) == 0 {
		return nil, fmt.Errorf("incomplete public reference")
	}
	return out, nil
}

func declText(n any) string {
	var b bytes.Buffer
	if err := format.Node(&b, token.NewFileSet(), n); err != nil {
		panic(err)
	}
	return b.String()
}

func (out publicDecls) collect(prefix string, f *ast.File) error {
	add := func(name, value string) error {
		if _, ok := out[prefix+name]; ok {
			return fmt.Errorf("duplicate declaration %s%s", prefix, name)
		}
		out[prefix+name] = value
		return nil
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil {
				recv := d.Recv.List[0]
				name = strings.TrimPrefix(declText(recv.Type), "*") + "." + name
				recv.Names = nil
			}
			// Parameter names carry no call-site semantics.
			for _, list := range []*ast.FieldList{d.Type.Params, d.Type.Results} {
				if list == nil {
					continue
				}
				var fields []*ast.Field
				for _, field := range list.List {
					for range max(1, len(field.Names)) {
						fields = append(fields, &ast.Field{Type: field.Type})
					}
				}
				list.List = fields
			}
			if err := add(name, declText(d)); err != nil {
				return err
			}
		case *ast.GenDecl:
			var expr string
			for i, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if err := add(s.Name.Name, declText(s)); err != nil {
						return err
					}
				case *ast.ValueSpec:
					if len(s.Values) > 0 || d.Tok != token.CONST {
						cp := *s
						cp.Names = []*ast.Ident{ast.NewIdent("_")}
						expr = d.Tok.String() + " " + declText(&cp)
					}
					for j, n := range s.Names {
						if n.Name == "_" {
							continue
						}
						val := expr
						if strings.Contains(expr, "iota") {
							val += fmt.Sprintf(" (iota=%d)", i)
						}
						if len(s.Names) > 1 {
							val += fmt.Sprintf(" [%d]", j)
						}
						if err := add(n.Name, val); err != nil {
							return err
						}
					}
				default:
					return fmt.Errorf("unknown declaration %T", spec)
				}
			}
		}
	}
	return nil
}

func changes(old, now publicDecls) ([]string, bool) {
	var log []string
	breaking := false
	for name, prev := range old {
		next, exists := now[name]
		if !exists {
			log = append(log, "REMOVED "+name)
		} else if next != prev {
			category := "CHANGED"
			if strings.Contains(prev, " struct{") || strings.Contains(prev, " struct {") {
				category = "STRUCT (review fields and unkeyed literals)"
			}
			log = append(log, fmt.Sprintf("%s %s: %s -> %s", category, name, prev, next))
		} else {
			continue
		}
		breaking = true
	}
	for name := range now {
		if _, ok := old[name]; !ok {
			log = append(log, "ADDED "+name)
		}
	}
	slices.Sort(log)
	return log, breaking
}

func TestP24CompareAPI(t *testing.T) {
	read := func(path string) publicDecls {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		d, err := readDecls(string(src))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return d
	}
	old, now := read(*beforeRef), read(*afterRef)
	log, bad := changes(old, now)
	t.Logf("%d -> %d declarations, %d changes", len(old), len(now), len(log))
	for _, msg := range log {
		t.Log(msg)
	}
	if bad {
		t.Fatal("potential compatibility break")
	}
}

func TestP24DeclarationChanges(t *testing.T) {
	parse := func(file, decl string) publicDecls {
		d, e := readDecls("## host\n### " + file + "\n~~~go\n" + decl + "\n~~~")
		if e != nil {
			t.Fatal(e)
		}
		return d
	}
	original := "type Page struct{ X int }\nfunc (p *Page) Show(x int)\nfunc Run()"
	old := parse("a", original)
	moved := parse("b", "// docs\ntype Page struct {X int}\nfunc (q *Page) Show( n int )\nfunc Run()\nfunc Added()")
	if diff, bad := changes(old, moved); bad || !slices.Equal(diff, []string{"ADDED host.Added"}) {
		t.Fatal(diff)
	}
	changed := parse("c", "type Page struct{ X int; Y bool }\nfunc (p *Page) Show(s string)")
	diff, bad := changes(old, changed)
	if !bad || len(diff) != 3 || !strings.HasPrefix(diff[0], "CHANGED host.Page.Show") || diff[1] != "REMOVED host.Run" || !strings.HasPrefix(diff[2], "STRUCT") {
		t.Fatal(diff)
	}
	if _, err := readDecls("## host\n~~~go\nfunc Broken("); err == nil {
		t.Fatal("malformed snapshot accepted")
	}
}
