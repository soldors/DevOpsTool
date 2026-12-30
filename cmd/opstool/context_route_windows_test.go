package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestUnpackPointInt16Negative(t *testing.T) {
	nx, ny := int16(-320), int16(-40)
	p := unpackPointInt16(uintptr(uint16(nx)) | uintptr(uint16(ny))<<16)
	if p.X != -320 || p.Y != -40 {
		t.Fatalf("point=%+v", p)
	}
	if got := packPoint16(p); int32(int16(got&0xFFFF)) != p.X || int32(int16((got>>16)&0xFFFF)) != p.Y {
		t.Fatalf("pack=%#x", got)
	}
}

func TestContextPanelMutualExclusion(t *testing.T) {
	d := d5Window(1)
	d.explorerV4 = true
	d.layout.sqlEmpty = false
	d.layout.sidebar = box(0, 100, 260, 600)
	d.layout.results = box(300, 180, 700, 500)
	d.layout.editor = box(300, 40, 700, 130)
	d.layout.sessionBar = box(300, 10, 700, 30)
	d.layout.inspector = box(1000, 100, 220, 600)
	d.layout.inspectorOn = true
	s := d.app.currentSession()
	s.result = d4WideResult(8, 10)

	gridPt := wapi.POINT{X: 500, Y: 500}
	if got := d.contextPanelAt(gridPt); got != contextPanelResult {
		t.Fatalf("grid panel=%v", got)
	}
	tree := d.v4VisibleContent(d.layout.sidebar, s)
	treePt := wapi.POINT{X: (tree.Left + tree.Right) / 2, Y: (tree.Top + tree.Bottom) / 2}
	if got := d.contextPanelAt(treePt); got != contextPanelExplorer {
		t.Fatalf("tree panel=%v", got)
	}
	editPt := wapi.POINT{X: 500, Y: 120}
	if got := d.contextPanelAt(editPt); got != contextPanelEditor {
		t.Fatalf("editor panel=%v", got)
	}
	tabPt := wapi.POINT{X: 500, Y: 20}
	if got := d.contextPanelAt(tabPt); got != contextPanelTabs {
		t.Fatalf("tab panel=%v", got)
	}
	drawerPt := wapi.POINT{X: 1100, Y: 300}
	if got := d.contextPanelAt(drawerPt); got != contextPanelInspector {
		t.Fatalf("drawer panel=%v", got)
	}
	gapPt := wapi.POINT{X: 275, Y: 500}
	if got := d.contextPanelAt(gapPt); got != contextPanelNone {
		t.Fatalf("gap panel=%v", got)
	}
}

func TestExplorerHitTestRejectsOutOfBounds(t *testing.T) {
	d := d5Window(1)
	content := box(0, 100, 240, 400)
	d.hits.reset()
	d.hits.addFocus(box(10, 120, 100, 20), act("explorer-node", "last", 0), "last")
	if _, kind := d.hitTestNode(content, -1, 150); kind != explorerNodeHitOutside {
		t.Fatalf("negative x kind=%v", kind)
	}
	if _, kind := d.hitTestNode(content, 100, 99); kind != explorerNodeHitOutside {
		t.Fatalf("negative y kind=%v", kind)
	}
	if _, kind := d.hitTestNode(content, 250, 150); kind != explorerNodeHitOutside {
		t.Fatalf("x past tree width kind=%v", kind)
	}
	if _, kind := d.hitTestNode(content, 100, 380); kind != explorerNodeHitEmpty {
		t.Fatalf("below last row kind=%v", kind)
	}
	if id, kind := d.hitTestNode(content, 20, 130); kind != explorerNodeHitNode || id != "last" {
		t.Fatalf("node kind=%v id=%s", kind, id)
	}
}

func TestRouteContextMenuResultDoesNotOpenExplorer(t *testing.T) {
	d := d5Window(1)
	d.hwnd = v22CreateParent(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.layout.results = box(300, 180, 700, 500)
	d.layout.sqlEmpty = false
	s := d.app.currentSession()
	s.result = d4WideResult(8, 10)
	assetBefore := s.assetID
	d.hits.reset()
	cell := box(480, 480, 80, 24)
	d.hits.addFocus(cell, act("cell", "c1", 0), "cell")

	pt := wapi.POINT{X: 500, Y: 490}
	if !d.routeContextMenu(pt, pt) || !d.explorerMenu.open {
		t.Fatal("result route did not open a context menu")
	}
	got := map[string]bool{}
	for _, item := range d.explorerMenu.items {
		got[item.label] = true
	}
	if !got["复制当前整行"] || got["刷新连接列表"] {
		t.Fatalf("wrong menu opened: %+v", got)
	}
	d.closeContextMenu()

	d.hits.reset()
	header := box(480, 230, 80, 30)
	d.hits.addFocus(header, act("grid-col", "c1", 0), "col")
	if !d.routeContextMenu(wapi.POINT{X: 500, Y: 240}, wapi.POINT{X: 500, Y: 240}) ||
		!d.explorerMenu.open {
		t.Fatal("column route did not open a context menu")
	}
	got = map[string]bool{}
	for _, item := range d.explorerMenu.items {
		got[item.label] = true
	}
	if !got["复制列名"] {
		t.Fatalf("wrong column menu: %+v", got)
	}
	d.closeContextMenu()

	h := &SlimScrollBarCore{DPI: 96}
	h.SetTrack(box(300, 590, 600, 10))
	s.view.gridHBar = h
	d.hits.reset()
	if !d.routeContextMenu(wapi.POINT{X: 500, Y: 595}, wapi.POINT{X: 500, Y: 595}) {
		t.Fatal("track interaction not consumed")
	}
	if d.explorerMenu.open {
		t.Fatal("scrollbar track opened a menu")
	}
	if s.assetID != assetBefore {
		t.Fatalf("result right-click changed session asset: %q -> %q", assetBefore, s.assetID)
	}
	d.hits.reset()
	if !d.routeContextMenu(wapi.POINT{X: 275, Y: 500}, wapi.POINT{X: 275, Y: 500}) {
		t.Fatal("panel gap not consumed")
	}
	if d.explorerMenu.open {
		t.Fatal("panel gap opened a menu")
	}
}
