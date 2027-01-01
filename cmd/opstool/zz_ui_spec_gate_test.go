//go:build windows

package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/soldors/winui/uitest"
	"github.com/twgh/xcgui/wapi"
)

type uiGateSource struct {
	name string
	tree *ast.File
}

func TestUISpecGate(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	set := token.NewFileSet()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var sources []uiGateSource
	bindings := map[string]ast.Expr{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, uiGateSource{path, tree})
		for _, decl := range tree.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || (group.Tok != token.CONST && group.Tok != token.VAR) {
				continue
			}
			var previous []ast.Expr
			for _, raw := range group.Specs {
				spec := raw.(*ast.ValueSpec)
				values := spec.Values
				if len(values) == 0 && group.Tok == token.CONST {
					values = previous
				}
				for i, name := range spec.Names {
					if i < len(values) {
						bindings[name.Name] = values[i]
					}
				}
				previous = values
			}
		}
	}
	if len(sources) == 0 {
		t.Fatal("no production Go sources scanned")
	}

	scan := func(t *testing.T, check func(string, ast.Node) string) {
		t.Helper()
		for _, src := range sources {
			ast.Inspect(src.tree, func(n ast.Node) bool {
				if message := check(src.name, n); message != "" {
					t.Errorf("%s %s", set.Position(n.Pos()), message)
				}
				return true
			})
		}
	}
	t.Run("ASTFontWeights", func(t *testing.T) {
		scan(t, func(_ string, node ast.Node) string {
			var weight ast.Expr
			switch n := node.(type) {
			case *ast.CompositeLit:
				if uiGateName(n.Type) == "fontSpec" && len(n.Elts) == 3 {
					weight = n.Elts[2]
				}
			case *ast.KeyValueExpr:
				if uiGateName(n.Key) == "weight" {
					weight = n.Value
				}
			case *ast.CallExpr:
				index := -1
				switch uiGateName(n.Fun) {
				case "makeNativeFont":
					index = 1
				case "SetFontWeight", "SetWeight":
					index = 0
				case "makeFaceFont", "makeFaceFontTenths", "makeStackFontTenths":
					index = 2
				case "CreateFontW":
					index = 4
				case "Call":
					if sel, ok := n.Fun.(*ast.SelectorExpr); ok && uiGateName(sel.X) == "createFont" {
						index = 4
					}
				}
				if index >= 0 && len(n.Args) > index {
					weight = n.Args[index]
				}
			}
			if v, ok := uiGateInteger(weight, bindings, 0); ok && v != 400 && v != 700 {
				return fmt.Sprintf("font weight %d must be 400 or 700", v)
			}
			return ""
		})
		for _, dpi := range []int32{96, 144} {
			p := newNativePainter(dpi, newTheme(false))
			func() {
				defer p.release()
				getObject := gdi32.NewProc("GetObjectW")
				for _, h := range p.fontHandles() {
					var font logFontW
					n, _, _ := getObject.Call(h, unsafe.Sizeof(font), uintptr(unsafe.Pointer(&font)))
					qualityOK := font.quality == 4 || font.quality == 5 || font.quality == 6
					if n != unsafe.Sizeof(font) || (font.weight != 400 && font.weight != 700) || !qualityOK {
						t.Fatalf("%d DPI font %#x bytes=%d weight=%d quality=%d", dpi, h, n, font.weight, font.quality)
					}
					if font.quality != defaultFontQuality {
						t.Fatalf("%d DPI default painter quality=%d, want %d", dpi, font.quality, defaultFontQuality)
					}
				}
			}()
		}
	})
	t.Run("ASTForbiddenAPIs", func(t *testing.T) {
		scan(t, func(file string, node ast.Node) string {
			var api string
			switch n := node.(type) {
			case *ast.Ident:
				api = n.Name
			case *ast.CallExpr:
				if uiGateName(n.Fun) == "NewProc" && len(n.Args) == 1 {
					api = uiGateString(n.Args[0], bindings, 0)
				}
			}
			switch api {
			case "RoundRect", "Ellipse":
				// Only the SDF renderer may fall back to these primitives when
				// AlphaBlend is unavailable.
				if file == "sdf_aa_windows.go" {
					return ""
				}
			case "MessageBox", "MessageBoxA", "MessageBoxW", "CreateCaret":
			default:
				return ""
			}
			return api + " is forbidden in the desktop UI"
		})
	})
	t.Run("ASTNoMagicColors", func(t *testing.T) {
		colorArg := map[string]int{
			"fillRect": 2, "fill": 2, "frame": 2, "hLine": 4, "vLine": 4,
			"textLeft": 3, "textRight": 3, "textCenter": 3, "drawNativeText": 3,
			"roundRect": 3, "roundFrame": 3, "aaFillRoundRect": 4, "aaStrokeRoundRect": 4,
			"FillAARoundedRect": 3, "StrokeAARoundedRect": 3,
			"FillAACircle": 4, "StrokeAACircle": 4, "DrawAALine": 5,
			"colorRef": 0, "argb": 0,
		}
		scan(t, func(file string, node ast.Node) string {
			switch file {
			case "theme_windows.go", "theme_workspace_windows.go", "theme_accent_windows.go",
				"theme_atomic_windows.go", "ui_tokens_windows.go", "ssh_term_render_windows.go":
				// Theme definitions and terminal protocol colors are the sources
				// of color values, not callers of semantic color roles.
				return ""
			}
			switch n := node.(type) {
			case *ast.CallExpr:
				name := uiGateName(n.Fun)
				switch name {
				case "rgb", "RGB":
					return "move RGB construction to the theme layer"
				}
				if index, exists := colorArg[name]; exists && index < len(n.Args) {
					if _, direct := n.Args[index].(*ast.BasicLit); direct {
						return "use a semantic color instead of a packed color literal"
					}
				}
			case *ast.BasicLit:
				if n.Kind != token.INT {
					return ""
				}
				value := strings.ToLower(strings.ReplaceAll(n.Value, "_", ""))
				if strings.HasPrefix(value, "0x") && len(value) == 8 {
					return "use a semantic color instead of " + n.Value
				}
			}
			return ""
		})
	})
	t.Run("ASTSingleLineEditSafety", func(t *testing.T) {
		scan(t, func(file string, node ast.Node) string {
			n, ok := node.(*ast.CallExpr)
			if !ok {
				return ""
			}
			switch uiGateName(n.Fun) {
			case "createFlatEdit", "createFlatEditID":
				if len(n.Args) >= 2 {
					if flags, ok := uiGateInteger(n.Args[1], bindings, 0); ok && flags&int64(editMultiline) != 0 {
						return "single-line EDIT style includes ES_MULTILINE"
					}
				}
			case "CreateWindowEx", "CreateWindowExW":
				if file != "flat_edit_windows.go" && len(n.Args) > 1 &&
					strings.EqualFold(uiGateString(n.Args[1], bindings, 0), "EDIT") {
					return "create EDIT through the shared input factory"
				}
			case "createFlatEditControl":
				if file != "flat_edit_windows.go" {
					return "choose the single-line or multiline EDIT entry point"
				}
			}
			return ""
		})
		d := uiGateWindow(96, false)
		defer d.painter.release()
		parent := v22CreateParent(t)
		input := d.createFlatEdit(parent, editPassword|editAutoHScroll, flatEditUI)
		if input == 0 {
			t.Fatal("create a native password EDIT")
		}
		defer wapi.DestroyWindow(input)
		style := wapi.GetWindowLongPtrW(input, windowStyle)
		if style&int(editMultiline) != 0 || style&int(editPassword) == 0 {
			t.Fatalf("password EDIT style = %#x", style)
		}
		wapi.SendMessageW(input, 0x0102, vkTabKey, 0)
		if got := nativeEditText(input); got != "" {
			t.Fatalf("Tab entered password EDIT text %q", got)
		}
	})
	t.Run("AllModulesLayoutAndTheme", testUIGateLayout)
	t.Run("SDFAntiAliasing", testUIGateSDF)
	t.Run("ZeroGDILeakAcrossModules", testUIGateHandles)
	t.Run("OffscreenDPIMatrix", testUIGateOffscreenDPI)
	t.Run("OffscreenHandleConvergence", testUIGateOffscreenHandleConvergence)
}

func uiGateName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func uiGateBinding(ident *ast.Ident, bindings map[string]ast.Expr) ast.Expr {
	if ident.Obj != nil {
		if spec, ok := ident.Obj.Decl.(*ast.ValueSpec); ok {
			for i, name := range spec.Names {
				if ident.Name == name.Name && i < len(spec.Values) {
					return spec.Values[i]
				}
			}
		}
		if assign, ok := ident.Obj.Decl.(*ast.AssignStmt); ok {
			for i, lhs := range assign.Lhs {
				if uiGateName(lhs) == ident.Name && i < len(assign.Rhs) {
					return assign.Rhs[i]
				}
			}
		}
	}
	return bindings[ident.Name]
}

func uiGateString(expr ast.Expr, bindings map[string]ast.Expr, depth int) string {
	if depth > 16 {
		return ""
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			value, _ := strconv.Unquote(e.Value)
			return value
		}
	case *ast.Ident:
		return uiGateString(uiGateBinding(e, bindings), bindings, depth+1)
	case *ast.ParenExpr:
		return uiGateString(e.X, bindings, depth+1)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return uiGateString(e.X, bindings, depth+1) + uiGateString(e.Y, bindings, depth+1)
		}
	}
	return ""
}

func uiGateInteger(expr ast.Expr, bindings map[string]ast.Expr, depth int) (int64, bool) {
	if depth > 16 {
		return 0, false
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.INT {
			v, err := strconv.ParseInt(e.Value, 0, 64)
			return v, err == nil
		}
	case *ast.Ident:
		return uiGateInteger(uiGateBinding(e, bindings), bindings, depth+1)
	case *ast.ParenExpr:
		return uiGateInteger(e.X, bindings, depth+1)
	case *ast.SelectorExpr:
		switch e.Sel.Name {
		case "ES_MULTILINE":
			return int64(editMultiline), true
		case "FW_MEDIUM":
			return 500, true
		case "FW_SEMIBOLD", "FW_DEMIBOLD":
			return 600, true
		}
	case *ast.CallExpr:
		if len(e.Args) == 1 {
			switch uiGateName(e.Fun) {
			case "int", "int32", "uint", "uint32", "uintptr", "WS_":
				return uiGateInteger(e.Args[0], bindings, depth+1)
			}
		}
	case *ast.BinaryExpr:
		a, aOK := uiGateInteger(e.X, bindings, depth+1)
		b, bOK := uiGateInteger(e.Y, bindings, depth+1)
		if aOK && bOK {
			switch e.Op {
			case token.ADD:
				return a + b, true
			case token.SUB:
				return a - b, true
			case token.MUL:
				return a * b, true
			case token.QUO:
				if b != 0 {
					return a / b, true
				}
			case token.OR:
				return a | b, true
			case token.AND:
				return a & b, true
			case token.AND_NOT:
				return a &^ b, true
			case token.SHL:
				if b >= 0 && b < 63 {
					return a << b, true
				}
			}
		}
	}
	return 0, false
}

func uiGateWindow(dpi int32, dark bool) *nativeWindow {
	app := newAppState()
	app.theme = newTheme(dark)
	app.sessions = nil
	app.tracer.enabled = true
	d := &nativeWindow{app: app, dpi: dpi, painter: newNativePainter(dpi, app.theme), explorerV4: true}
	d.paintHover = &d.windowHover
	return d
}

func testOffscreenSurface(t *testing.T, width int32) paintBuffer {
	t.Helper()
	buf, _, ok := newIconBitmap(0, width)
	if !ok {
		t.Fatalf("allocate %dpx offscreen DIB", width)
	}
	t.Cleanup(buf.release)
	return buf
}

func testUIGateLayout(t *testing.T) {
	getPixel := gdi32.NewProc("GetPixel")
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%ddpi/dark=%t", dpi, dark), func(t *testing.T) {
				runtime.LockOSThread()
				t.Cleanup(runtime.UnlockOSThread)
				d := uiGateWindow(dpi, dark)
				t.Cleanup(func() { p17ReleaseWindowGDI(d) })
				buf := testOffscreenSurface(t, d.px(1280))
				for _, width := range []int32{980, 1280} {
					client := box(0, 0, d.px(width), d.px(800))
					for _, m := range moduleOrder {
						d.app.module = m
						d.paintFrame(buf.dc, client, false)
						l := d.layout
						var side, main wapi.RECT
						switch m {
						case moduleSQL:
							side, main = l.sidebar, l.emptyCard
						case moduleAPI:
							side, main = d.apiFrameRects(l.workArea)
						case moduleSSH:
							side, main = d.sshCards(l.workArea)
						default:
							main = l.workArea
						}
						if main.Top != l.topBar.Bottom || main.Bottom != l.statusBar.Top || main.Right != client.Right {
							t.Fatalf("%v %dpx main pane=%+v client=%+v", m, width, main, client)
						}
						if side == (wapi.RECT{}) {
							if main.Left != 0 {
								t.Fatalf("%v work pane starts at %d", m, main.Left)
							}
							continue
						}
						want := int32(SidebarDefaultWidth)
						if width < sidebarCompactAt {
							want = SidebarCompactWidth
						}
						if side.Left != 0 || side.Top != main.Top || side.Bottom != main.Bottom ||
							side.Right != main.Left || side.Right != d.px(want) {
							t.Fatalf("%v %dpx side=%+v main=%+v; divider must be at %d", m, width, side, main, d.px(want))
						}
						y := main.Bottom - d.px(60)
						sideColor, _, _ := getPixel.Call(buf.dc, uintptr(d.px(2)), uintptr(y))
						mainColor, _, _ := getPixel.Call(buf.dc, uintptr(main.Right-d.px(2)), uintptr(y))
						if sideColor != colorRef(d.ideSideBg()) || mainColor != colorRef(d.ideMainBg()) || sideColor == mainColor {
							t.Fatalf("%v %dpx side/main colors %#x / %#x", m, width, sideColor, mainColor)
						}
					}
				}
				d.app.api = apiState{activeColl: -1, activeReq: -1, activeEnv: -1}
				d.app.module = moduleAPI
				d.paintFrame(buf.dc, box(0, 0, d.px(1280), d.px(800)), false)
				hits := nightHits(d)
				if len(hits["api-new-menu"]) == 0 || len(hits["api-splitter"]) != 0 || len(hits["api-env-menu"]) != 0 {
					t.Fatalf("empty API workspace retained request controls: %v", hits)
				}
			})
		}
	}
}

func testUIGateSDF(t *testing.T) {
	buf := testOffscreenSurface(t, 100)
	p := newNativePainter(96, newTheme(false))
	defer p.release()
	getPixel := gdi32.NewProc("GetPixel")
	for _, shape := range []struct {
		name string
		draw func()
	}{
		{"rounded rectangle", func() { FillAARoundedRect(buf.dc, box(8, 8, 50, 34), 12, themeShadow) }},
		{"circle", func() { FillAACircle(buf.dc, 35, 30, 14, themeShadow) }},
		{"diagonal line", func() { DrawAALine(buf.dc, 10, 12, 53, 38, themeShadow, 1.5) }},
	} {
		p.fillRect(buf.dc, box(0, 0, 100, 100), themeWhite)
		shape.draw()
		intermediate := 0
		for y := 6; y < 49; y++ {
			for x := 6; x < 61; x++ {
				color, _, _ := getPixel.Call(buf.dc, uintptr(x), uintptr(y))
				if color > 0 && color < colorRef(themeWhite) {
					intermediate++
				}
			}
		}
		if intermediate == 0 {
			t.Errorf("%s has no intermediate edge pixels", shape.name)
		}
	}
	const edge = 100
	pixels := make([]uint32, edge*edge)
	DrawSoftShadow(pixels, edge, edge, box(20, 20, 60, 60), RadiusModal, 96, false)
	if center, near, far := pixels[50*edge+50], pixels[85*edge+50]>>24, pixels[99*edge+50]>>24; center != 0 || near <= far {
		t.Fatalf("shadow must fade outside the card, got center=%#x near=%d far=%d", center, near, far)
	}
}

func testUIGateHandles(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	d := uiGateWindow(96, false)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	defer d.closeMenuPopup()
	defer d.closeModal()
	client := box(0, 0, 1280, 800)
	buf := testOffscreenSurface(t, client.Right)
	cycle := func() {
		for _, dark := range []bool{false, true} {
			d.ApplyThemeAtomic(ThemeMode(dark))
			for _, m := range moduleOrder {
				d.app.module = m
				d.paintFrame(buf.dc, client, false)
				switch m {
				case moduleSQL:
					d.openBlankExplorerMenu(&session{}, 40, 80)
					if !d.explorerMenu.open || d.explorerMenuHwnd == 0 {
						t.Fatal("context menu failed to open")
					}
					d.closeMenuPopup()
					if d.explorerMenu.open || d.explorerMenuHwnd != 0 {
						t.Fatal("context menu failed to close")
					}
				case moduleAPI:
					d.openToolPopup("api-method", box(10, 10, 120, 30))
					sh := d.toolPopup.shadow
					if sh == 0 || !wapi.IsWindowVisible(sh) {
						t.Fatal("missing native dropdown shadow")
					}
					d.closeToolPopup()
					if wapi.IsWindowVisible(sh) {
						t.Fatal("stale dropdown shadow")
					}
				case moduleSSH:
					d.openSSHHostForm()
					if !d.modal.open || d.modal.winuiWin == nil || d.modal.kind != modalSSHHost {
						t.Fatal("SSH host modal failed to open")
					}
					d.closeModal()
					if d.modal.open || d.modal.winuiWin != nil || d.app.ssh.hostForm.open {
						t.Fatal("SSH host modal failed to close")
					}
				}
			}
			pumpMessages()
		}
		flushIconGDI.Call()
	}
	// Compare the same quiescent state on both sides of the ten cycles.
	// Closing native menus posts WM_CLOSE. Drain these messages on the
	// window thread and require stable counts, never a minimum reading.
	settled := func() int {
		g, _, err := uitest.StableHandleBaseline(func() (int, int) {
			pumpMessages()
			flushIconGDI.Call()
			return gdiHandleCount(), userHandleCount()
		})
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	cycle()
	runtime.GC()
	before := settled()
	if before == 0 {
		t.Fatal("GetGuiResources could not read GDI objects")
	}
	for range 10 {
		cycle()
	}
	after := settled()
	t.Logf("GR_GDIOBJECTS before=%d after=%d delta=%d", before, after, after-before)
	if after == 0 || after > before {
		t.Fatalf("GDI objects grew or could not be read: %d -> %d", before, after)
	}
}
