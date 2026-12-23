package main

// snippet_dialog_shot_windows_test.go · 离屏检查 520px 片段弹窗与收藏悬停按钮。

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"

	"opstool/internal/sqlstore"
)

func TestV40SnippetDialogRealWindow(t *testing.T) {
	if os.Getenv("GLM_SNIPPET_WINDOW") == "" {
		t.Skip("GLM_SNIPPET_WINDOW 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := v4TestSession()
	d.favoritesStore = sqlstore.OpenFavorites(filepath.Join(t.TempDir(), "favorites.json"))
	t.Setenv("AppData", t.TempDir())
	d.instance = wapi.GetModuleHandleW("")
	parent := wapi.CreateWindowEx(0, "STATIC", "", xcc.WS_(0x00CF0000),
		0, 0, 640, 480, 0, 0, d.instance, 0)
	if parent == 0 {
		t.Fatal("create parent")
	}
	d.hwnd = parent
	var saved sqlstore.FavoriteItem
	d.openSnippetDialogWithCallback(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet, Title: "窗口测试",
		Group: "测试", SQL: "SELECT 42;", Dialect: "postgres", Trigger: "oldtrigger"}, func(item sqlstore.FavoriteItem) { saved = item })
	if !d.snippetDlg.open || d.snippetDlg.hwnd == 0 {
		t.Fatal("snippet dialog not created")
	}
	if got := nativeEditText(d.snippetDlg.titleEdit); got != "窗口测试" {
		t.Fatalf("title edit=%q", got)
	}
	set := func(edit uintptr, text string) {
		buf, _ := windows.UTF16PtrFromString(text)
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(buf)))
	}
	set(d.snippetDlg.sqlEdit, "SELECT 43;")
	if d.snippetDlg.triggerEdit != 0 {
		t.Fatal("favorite editor must not expose a shortcut trigger")
	}
	d.snippetDialogSave()
	items := d.favoritesStore.Items()
	if len(items) != 1 || items[0].Title != "窗口测试" || items[0].Group != "测试" || items[0].SQL != "SELECT 43;" || items[0].Trigger != "" {
		t.Fatalf("saved items=%+v", items)
	}
	if saved.Path == "" || saved.Path != items[0].Path {
		t.Fatalf("snippet file path not retained: saved=%+v item=%+v", saved, items[0])
	}
	if raw, err := os.ReadFile(saved.Path); err != nil || string(raw) != "SELECT 43;" {
		t.Fatalf("snippet file=%q err=%v", raw, err)
	}
	if d.snippetDlg.open {
		t.Fatal("dialog stayed open after save")
	}
	procDestroyWindow.Call(parent)
}

func saveDIBImage(t *testing.T, path string, pixels []uint32, stride, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := pixels[y*stride+x]
			img.Set(x, y, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestV40SnippetDialogShot(t *testing.T) {
	out := os.Getenv("GLM_SNIPPET_SHOT")
	if out == "" {
		t.Skip("GLM_SNIPPET_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		d, s := v4TestSession()
		d.app.theme = newTheme(dark)
		d.painter = newNativePainter(96, d.app.theme)
		d.snippetDlg = snippetDialogState{
			open: true, titleEdit: 1, groupEdit: 2, sqlEdit: 3, dialect: 1,
			editingID: "snippet-1", sessionID: s.id, layout: d.snippetLayout(),
		}
		w, h := int(d.snippetDlg.layout.width), int(d.snippetDlg.layout.height)
		surface, pixels, ok := newIconBitmap(0, int32(max(w, h)))
		if !ok {
			t.Skip("no memory DIB")
		}
		d.paintSnippetDialog(surface.dc)
		flushIconGDI.Call()
		name := "snippet-light.png"
		if dark {
			name = "snippet-dark.png"
		}
		saveDIBImage(t, filepath.Join(out, name), pixels, int(max(w, h)), w, h)
		surface.release()
	}
}

func TestV40FavoriteHoverShot(t *testing.T) {
	out := os.Getenv("GLM_FAV_HOVER_SHOT")
	if out == "" {
		t.Skip("GLM_FAV_HOVER_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	d, s := v4TestSession()
	d.favoritesStore = sqlstore.OpenFavorites("")
	_ = d.favoritesStore.Upsert(sqlstore.FavoriteItem{ID: "pin", Kind: sqlstore.FavoriteKindSnippet,
		Title: "本周订单", Group: "常用", Dialect: "postgres", Pinned: true,
		SQL: "SELECT * FROM sales.orders WHERE created_at >= now() - interval '7 days';"})
	s.explorer.tab = v4TabFavorites
	s.explorer.fav[s.explorer.nodes[explorerRootID("pg1")].children[0]] = false
	edge, height := d.px(268), int(d.px(760))
	surface, pixels, ok := newIconBitmap(0, int32(max(edge, int32(height))))
	if !ok {
		t.Skip("no memory DIB")
	}
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}
	d.layout = d.computeLayout(rect)
	// 先绘制一次，得到行命中，再把鼠标放到第一行并显示 tooltip。
	d.paintExplorerV4(surface.dc, rect, s)
	d.windowHover.move(0, edge/2, d.px(v4HeaderH+v4SearchPadV*2+v4SearchH+v4ContentPadTop+v4FilterBarH+v4SectionH+v4FavRowH/2))
	tipY := d.px(v4HeaderH + v4SearchPadV*2 + v4SearchH + v4ContentPadTop + v4FilterBarH + v4SectionH + v4FavRowH)
	d.explorerTip = explorerTooltip{key: "fav:pin", text: "SELECT * FROM sales.orders WHERE created_at >= now() - interval '7 days';", x: edge / 2, y: tipY, visible: true}
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	flushIconGDI.Call()
	saveDIBImage(t, filepath.Join(out, "favorite-hover.png"), pixels, int(max(edge, int32(height))), int(edge), height)
	surface.release()
}
