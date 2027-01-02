package uitest

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/widget"
	"golang.org/x/sys/windows"
)

const (
	p36WGroup   host.WidgetID = 7101
	p36WBtnA    host.WidgetID = 7102
	p36WBtnB    host.WidgetID = 7103
	p36WBtnDis  host.WidgetID = 7104
	p36WClipped host.WidgetID = 7105
	p36WEdit1   host.WidgetID = 7106
	p36WEdit2   host.WidgetID = 7107

	p36CmdA   host.CommandID = 71
	p36CmdB   host.CommandID = 72
	p36CmdDis host.CommandID = 73
)

type p36OccOverlay struct {
	r gfx.Rect
}

func (o *p36OccOverlay) DrawOverlay(f *host.Frame, _ gfx.Rect) gfx.Rect { return o.r }

type p36TreeFixtureView struct {
	windowName string
	rects      map[host.WidgetID]gfx.Rect
	edit1      host.Edit
	passEdit   host.Edit
	editBox1   gfx.Rect
	editBox2   gfx.Rect
}

func newP36TreeFixtureView(windowName string) *p36TreeFixtureView {
	v := &p36TreeFixtureView{
		windowName: windowName,
		rects:      make(map[host.WidgetID]gfx.Rect, 8),
	}
	v.edit1 = host.Edit{Value: "机密正文SecretBody789"}
	v.passEdit = host.Edit{Value: "超密口令Pass999", Password: true}
	return v
}

func (v *p36TreeFixtureView) Draw(f *host.Frame) {
	b, px, th := f.Bounds, f.Px, f.Theme
	f.Fill(b, th.PageCanvas)
	gr := gfx.Rect{Left: b.Left + px(16), Top: b.Top + px(12), Right: b.Left + px(300), Bottom: b.Top + px(180)}
	v.rects[p36WGroup] = gr
	v.rects[p36WBtnA] = gfx.Rect{Left: gr.Left + px(12), Top: gr.Top + px(20), Right: gr.Left + px(124), Bottom: gr.Top + px(50)}
	v.rects[p36WBtnB] = gfx.Rect{Left: gr.Left + px(12), Top: gr.Top + px(60), Right: gr.Left + px(124), Bottom: gr.Top + px(90)}
	v.rects[p36WBtnDis] = gfx.Rect{Left: gr.Left + px(140), Top: gr.Top + px(20), Right: gr.Left + px(268), Bottom: gr.Top + px(50)}
	widget.Button(f, p36WBtnA, p36CmdA, v.rects[p36WBtnA], "保存草稿", widget.Style(0))
	widget.Button(f, p36WBtnB, p36CmdB, v.rects[p36WBtnB], "提交订单", widget.Primary)
	widget.Button(f, p36WBtnDis, p36CmdDis, v.rects[p36WBtnDis], "不可用动作", widget.Disabled)

	clipTop := f.Bounds.Top
	v.rects[p36WClipped] = gfx.Rect{Left: b.Left + px(330), Top: clipTop - px(10), Right: b.Left + px(450), Bottom: clipTop + px(20)}
	f.Fill(v.rects[p36WClipped], th.CardSurface)

	v.editBox1 = gfx.Rect{Left: b.Left + px(330), Top: b.Top + px(60), Right: b.Left + px(450), Bottom: b.Top + px(90)}
	v.editBox2 = gfx.Rect{Left: b.Left + px(330), Top: b.Top + px(100), Right: b.Left + px(450), Bottom: b.Top + px(130)}
	_, _ = widget.TextField(f, p36WEdit1, &v.edit1, v.editBox1)
	_, _ = widget.TextField(f, p36WEdit2, &v.passEdit, v.editBox2)
}

func (v *p36TreeFixtureView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func (v *p36TreeFixtureView) AccessibilityContent() host.AccessibilityContent {
	return host.AccessibilityContent{WindowName: v.windowName, Enabled: true, Nodes: v.flatNodes()}
}

func (v *p36TreeFixtureView) flatNodes() []host.AccessibilityNode {
	rA, rB, rD, rC := v.rects[p36WBtnA], v.rects[p36WBtnB], v.rects[p36WBtnDis], v.rects[p36WClipped]
	return []host.AccessibilityNode{
		{ID: p36WBtnA, Role: host.AccessibilityRoleButton, Name: "保存草稿", Enabled: true, Rect: rA},
		{ID: p36WBtnB, Role: host.AccessibilityRoleButton, Name: "提交订单", Enabled: true, Rect: rB},
		{ID: p36WBtnDis, Role: host.AccessibilityRoleButton, Name: "不可用动作", Enabled: false, Rect: rD},
		{ID: p36WClipped, Role: host.AccessibilityRoleButton, Name: "半高裁剪项", Enabled: true, Rect: rC},
	}
}

func (v *p36TreeFixtureView) AccessibilityTree() host.AccessibilityTreeContent {
	rG := v.rects[p36WGroup]
	rA, rB, rD, rC := v.rects[p36WBtnA], v.rects[p36WBtnB], v.rects[p36WBtnDis], v.rects[p36WClipped]
	nodes := []host.AccessibilityTreeNode{
		{ID: p36WGroup, ParentID: 0, Role: host.AccessibilityRoleGroup, Name: "导航分组", Enabled: true, Focusable: true, Rect: rG},
		{ID: p36WBtnA, ParentID: p36WGroup, Role: host.AccessibilityRoleButton, Name: "保存草稿", Enabled: true, Focusable: true, Rect: rA},
		{ID: p36WBtnB, ParentID: p36WGroup, Role: host.AccessibilityRoleButton, Name: "提交订单", Enabled: true, Focusable: true, Rect: rB},
		{ID: p36WBtnDis, ParentID: p36WGroup, Role: host.AccessibilityRoleButton, Name: "不可用动作", Enabled: false, Focusable: true, Rect: rD},
		{ID: p36WClipped, ParentID: 0, Role: host.AccessibilityRoleButton, Name: "半高裁剪项", Enabled: true, Focusable: true, Rect: rC},
		host.AccessibilityTreeNode{ID: p36WEdit1, ParentID: 0, Role: host.AccessibilityRoleText, Name: "伪造原生副本", Enabled: true, Rect: v.editBox1},
		host.AccessibilityTreeNode{ID: p36WEdit2, ParentID: 0, Role: host.AccessibilityRoleButton, Name: "机密正文SecretBody789", Enabled: true, Rect: v.editBox2},
	}
	return host.AccessibilityTreeContent{Enabled: true, Nodes: nodes}
}

func readBoolProp(elem uintptr, prop int32) (uint16, bool) {
	vt, val, hr := win32.UIAClientProperty(elem, prop)
	if hr < 0 || vt != win32.VariantBool {
		return vt, false
	}
	return vt, val&0xffff != 0
}

type p36TreeStep1Res struct {
	err                                          error
	tid                                          uint32
	rootName                                     string
	rootEn                                       bool
	groupChildren                                []string
	b1Name, b2Name, b3Name, backAName, backBName string
	endIsNull                                    bool
	firstChildName, lastChildName                string
	sameGroup, sameRuntimeID, differentGroup     bool
	parentIsGroup                                bool
	disVT                                        uint16
	disEnabled                                   bool
	clipRect                                     gfx.Rect
}

type p36TreeStep2Res struct {
	err                error
	focBProp, focAProp bool
	focElemName        string
	focHR              int32
	hitName            string
	hitHR              int32
	setFocusHR         int32
}

type p36TreePrivacyRes struct {
	err                                  error
	customLabelWalkerHits, totalWalkerN  int
	findAllCustomLabelHits, totalFindAll int
	secretLeak, fakeNativeFound          bool
}

func TestP36ClientTree(t *testing.T) {
	const (
		rootName = "P36 控件级无障碍树窗口"
		secret1  = "机密正文SecretBody789"
		secret2  = "超密口令Pass999"
	)
	customLabels := map[string]bool{
		"导航分组": true, "保存草稿": true, "提交订单": true, "不可用动作": true, "半高裁剪项": true,
	}
	baseLive := win32.LiveSimpleProviderCount()
	baseProxies := win32.LiveUIAProxyCount()
	client := startP36UIAClient(t)
	defer client.close()

	uiThreadID := windows.GetCurrentThreadId()
	v := newP36TreeFixtureView(rootName)
	title := p36UniqueTitle("P36ClientTree")
	var hwnd uintptr
	var heldRoot uintptr // owned on client thread only
	var flowErr error

	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: title, Width: 640, Height: 400, Theme: gfx.DefaultTheme(false)}, v)
		if err != nil {
			return err
		}
		hwnd = p36FindMainHWND(w, title)
		if hwnd == 0 {
			w.Close()
			return p36Err("main window HWND not found")
		}
		win32.Activate(hwnd)
		win32.SetFocus(hwnd)
		p36DrawNow(w)

		var expectedClipScreen gfx.Rect
		var btnBCenter gfx.Point
		for _, n := range mustSnapshot(t, w).Nodes {
			if n.ID == p36WClipped {
				expectedClipScreen = n.ScreenRect
			}
			if n.ID == p36WBtnB {
				btnBCenter = gfx.Point{X: (n.ScreenRect.Left + n.ScreenRect.Right) / 2, Y: (n.ScreenRect.Top + n.ScreenRect.Bottom) / 2}
			}
		}
		if expectedClipScreen.Bottom <= expectedClipScreen.Top || btnBCenter.X == 0 {
			w.Close()
			return p36Err("missing clipped/buttonB in flat snapshot")
		}

		steps := []func(next func(error)){
			// 1. Root properties, custom group hierarchy, sibling/parent navigation, RuntimeId identity, disabled, clipped rect.
			func(next func(error)) {
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) p36TreeStep1Res {
					r := p36TreeStep1Res{tid: windows.GetCurrentThreadId()}
					rootElem, hr := win32.UIAClientElementFromHandle(auto, hwnd)
					if hr < 0 || rootElem == 0 {
						r.err = p36Err("ElementFromHandle hr=0x%x", uint32(hr))
						return r
					}
					heldRoot = rootElem
					win32.UIAClientAddRefIUnknown(heldRoot)
					defer win32.UIAClientRelease(rootElem)

					r.rootName, _ = p36NameOfElem(rootElem)
					_, r.rootEn = readBoolProp(rootElem, win32.UIAPropertyIsEnabled)

					walkerRaw, wHr := win32.UIAClientGetTreeWalker(auto, 0)
					if wHr < 0 || walkerRaw == 0 {
						r.err = p36Err("RawViewWalker hr=0x%x", uint32(wHr))
						return r
					}
					defer win32.UIAClientRelease(walkerRaw)
					walkerCtrl, wcHr := win32.UIAClientGetTreeWalker(auto, 1)
					if wcHr < 0 || walkerCtrl == 0 {
						r.err = p36Err("ControlViewWalker hr=0x%x", uint32(wcHr))
						return r
					}
					defer win32.UIAClientRelease(walkerCtrl)

					groupEl, gErr := p36WalkerChildByName(walkerRaw, rootElem, "导航分组")
					if gErr != nil || groupEl == 0 {
						r.err = p36Err("custom group not found via walker: %v", gErr)
						return r
					}
					defer win32.UIAClientRelease(groupEl)
					clEl, cErr := p36WalkerChildByName(walkerRaw, rootElem, "半高裁剪项")
					if cErr != nil || clEl == 0 {
						r.err = p36Err("clipped custom node not found: %v", cErr)
						return r
					}
					defer win32.UIAClientRelease(clEl)
					clL, clT, clR, clB, _ := win32.UIAClientBoundingRect(clEl)
					r.clipRect = gfx.Rect{Left: clL, Top: clT, Right: clR, Bottom: clB}

					r.groupChildren, r.err = p36WalkerChildrenNames(walkerRaw, groupEl)
					if r.err != nil {
						return r
					}
					// Sibling chain: FirstChild=btnA -> Next=btnB -> Next=btnD -> Next=NULL.
					b1, hb1 := win32.UIAClientWalkerFirstChild(walkerRaw, groupEl)
					if hb1 < 0 || b1 == 0 {
						r.err = p36Err("group FirstChild failed hr=0x%x", uint32(hb1))
						return r
					}
					r.b1Name, _ = p36NameOfElem(b1)
					b2, h2 := win32.UIAClientWalkerNextSibling(walkerRaw, b1)
					if h2 < 0 || b2 == 0 {
						win32.UIAClientRelease(b1)
						r.err = p36Err("NextSibling of btnA failed")
						return r
					}
					r.b2Name, _ = p36NameOfElem(b2)
					b3, h3 := win32.UIAClientWalkerNextSibling(walkerRaw, b2)
					if h3 < 0 || b3 == 0 {
						win32.UIAClientRelease(b1)
						win32.UIAClientRelease(b2)
						r.err = p36Err("NextSibling of btnB failed")
						return r
					}
					r.b3Name, _ = p36NameOfElem(b3)
					none, hNone := win32.UIAClientWalkerNextSibling(walkerRaw, b3)
					r.endIsNull = hNone >= 0 && none == 0
					if none != 0 {
						win32.UIAClientRelease(none)
					}
					// Reverse: PreviousSibling of b3 -> b2, PreviousSibling -> b1.
					pb2, _ := win32.UIAClientWalkerPreviousSibling(walkerRaw, b3)
					if pb2 != 0 {
						r.backBName, _ = p36NameOfElem(pb2)
					}
					pb1, _ := win32.UIAClientWalkerPreviousSibling(walkerRaw, pb2)
					if pb1 != 0 {
						r.backAName, _ = p36NameOfElem(pb1)
						win32.UIAClientRelease(pb1)
					}
					if pb2 != 0 {
						win32.UIAClientRelease(pb2)
					}
					win32.UIAClientRelease(b1)
					win32.UIAClientRelease(b2)
					win32.UIAClientRelease(b3)

					// First/Last child by name on group.
					fc, hf := win32.UIAClientWalkerFirstChild(walkerRaw, groupEl)
					if hf >= 0 && fc != 0 {
						r.firstChildName, _ = p36NameOfElem(fc)
						win32.UIAClientRelease(fc)
					}
					lc, hl := win32.UIAClientWalkerLastChild(walkerRaw, groupEl)
					if hl >= 0 && lc != 0 {
						r.lastChildName, _ = p36NameOfElem(lc)
						win32.UIAClientRelease(lc)
					}

					// Same logical group through ControlViewWalker -> CompareElements and CompareRuntimeIds true.
					groupEl2, g2Err := p36WalkerChildByName(walkerCtrl, rootElem, "导航分组")
					if g2Err != nil || groupEl2 == 0 {
						r.err = p36Err("ControlViewWalker group lookup failed: %v", g2Err)
						return r
					}
					defer win32.UIAClientRelease(groupEl2)
					r.sameGroup, _ = win32.UIAClientCompareElements(auto, groupEl, groupEl2)
					sa1, hr1 := win32.UIAClientGetRuntimeID(groupEl)
					sa2, hr2 := win32.UIAClientGetRuntimeID(groupEl2)
					if hr1 >= 0 && hr2 >= 0 && sa1 != 0 && sa2 != 0 {
						r.sameRuntimeID, _ = win32.UIAClientCompareRuntimeIDs(auto, sa1, sa2)
					}
					win32.SafeArrayDestroyHandle(sa1)
					win32.SafeArrayDestroyHandle(sa2)
					r.differentGroup, _ = win32.UIAClientCompareElements(auto, groupEl, clEl)

					// Parent of a child button found via sibling chain: get btnB via childByName for clean ref.
					btnAEl, baErr := p36WalkerChildByName(walkerRaw, groupEl, "保存草稿")
					if baErr != nil || btnAEl == 0 {
						r.err = p36Err("find btnA failed")
						return r
					}
					pEl, hp := win32.UIAClientWalkerParent(walkerRaw, btnAEl)
					win32.UIAClientRelease(btnAEl)
					if hp >= 0 && pEl != 0 {
						r.parentIsGroup, _ = win32.UIAClientCompareElements(auto, pEl, groupEl)
						win32.UIAClientRelease(pEl)
					}

					disEl, dErr := p36WalkerChildByName(walkerRaw, groupEl, "不可用动作")
					if dErr != nil || disEl == 0 {
						r.err = p36Err("find disabled failed")
						return r
					}
					defer win32.UIAClientRelease(disEl)
					r.disVT, r.disEnabled = readBoolProp(disEl, win32.UIAPropertyIsEnabled)
					return r
				}, func(r p36TreeStep1Res, ok bool) error {
					if !ok || r.err != nil {
						return p36Err("step1 failed ok=%v err=%v", ok, r.err)
					}
					if r.tid == 0 || r.tid == uiThreadID {
						return p36Err("client thread not distinct: %d ui=%d", r.tid, uiThreadID)
					}
					if r.rootName != rootName || !r.rootEn {
						return p36Err("root name/enabled wrong: %q %v", r.rootName, r.rootEn)
					}
					if !slices.Equal(r.groupChildren, []string{"保存草稿", "提交订单", "不可用动作"}) {
						return p36Err("group children mismatch: %v", r.groupChildren)
					}
					if r.b1Name != "保存草稿" || r.b2Name != "提交订单" || r.b3Name != "不可用动作" ||
						r.backBName != "提交订单" || r.backAName != "保存草稿" || !r.endIsNull {
						return p36Err("sibling chain mismatch: %q/%q/%q rev=%q/%q endNull=%v",
							r.b1Name, r.b2Name, r.b3Name, r.backBName, r.backAName, r.endIsNull)
					}
					if r.firstChildName != "保存草稿" || r.lastChildName != "不可用动作" {
						return p36Err("group first/last wrong: %q/%q", r.firstChildName, r.lastChildName)
					}
					if !r.sameGroup || !r.sameRuntimeID || r.differentGroup || !r.parentIsGroup {
						return p36Err("identity/parent wrong: same=%v rtid=%v diff=%v parent=%v", r.sameGroup, r.sameRuntimeID, r.differentGroup, r.parentIsGroup)
					}
					if r.disVT != win32.VariantBool || r.disEnabled {
						return p36Err("disabled IsEnabled wrong")
					}
					if r.clipRect != expectedClipScreen {
						return p36Err("clipped BoundingRectangle=%+v want %+v", r.clipRect, expectedClipScreen)
					}
					return nil
				}, next)
			},

			// 2. Focus via real click, HasKeyboardFocus, GetFocusedElement, ElementFromPoint, unsupported SetFocus.
			func(next func(error)) {
				win32.Activate(hwnd)
				win32.SetFocus(hwnd)
				rB := v.rects[p36WBtnB]
				cx, cy := (rB.Left+rB.Right)/2, (rB.Top+rB.Bottom)/2
				lp := uintptr(uint32(cx)&0xffff | (uint32(cy)&0xffff)<<16)
				win32.Send(hwnd, 0x0201, 1, lp)
				win32.Send(hwnd, 0x0202, 0, lp)
				p36DrawNow(w)
				snap, ok := w.AccessibilitySnapshot()
				focB := false
				if ok {
					for _, n := range snap.Nodes {
						if n.ID == p36WBtnB {
							focB = n.Focused
						}
					}
				}
				if !focB {
					next(p36Err("button B not focused after real click: focus=%x hwnd=%x", win32.Focus(), hwnd))
					return
				}
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) p36TreeStep2Res {
					r := p36TreeStep2Res{}
					rootElem, hr := win32.UIAClientElementFromHandle(auto, hwnd)
					if hr < 0 {
						r.err = p36Err("EFH failed")
						return r
					}
					defer win32.UIAClientRelease(rootElem)
					walker, _ := win32.UIAClientGetTreeWalker(auto, 0)
					if walker == 0 {
						r.err = p36Err("walker nil")
						return r
					}
					defer win32.UIAClientRelease(walker)
					gEl, gErr := p36WalkerChildByName(walker, rootElem, "导航分组")
					if gErr != nil || gEl == 0 {
						r.err = p36Err("group not found in step2")
						return r
					}
					defer win32.UIAClientRelease(gEl)
					bA, _ := p36WalkerChildByName(walker, gEl, "保存草稿")
					bB, _ := p36WalkerChildByName(walker, gEl, "提交订单")
					if bA == 0 || bB == 0 {
						if bA != 0 {
							win32.UIAClientRelease(bA)
						}
						r.err = p36Err("buttons not found by name walker under group")
						return r
					}
					defer win32.UIAClientRelease(bA)
					defer win32.UIAClientRelease(bB)
					_, r.focBProp = readBoolProp(bB, win32.UIAPropertyHasKeyboardFocus)
					_, r.focAProp = readBoolProp(bA, win32.UIAPropertyHasKeyboardFocus)
					r.setFocusHR = win32.UIAClientElementSetFocus(bB)

					fe, hf := win32.UIAClientGetFocusedElement(auto)
					r.focHR = hf
					if hf >= 0 && fe != 0 {
						r.focElemName, _ = p36NameOfElem(fe)
						win32.UIAClientRelease(fe)
					}
					pe, hp := win32.UIAClientElementFromPoint(auto, btnBCenter.X, btnBCenter.Y)
					r.hitHR = hp
					if hp >= 0 && pe != 0 {
						r.hitName, _ = p36NameOfElem(pe)
						win32.UIAClientRelease(pe)
					}
					return r
				}, func(r p36TreeStep2Res, ok bool) error {
					if !ok || r.err != nil {
						return p36Err("step2 failed ok=%v err=%v", ok, r.err)
					}
					if !r.focBProp || r.focAProp {
						return p36Err("HasKeyboardFocus wrong: btnB=%v btnA=%v", r.focBProp, r.focAProp)
					}
					if r.hitHR < 0 || r.hitName != "提交订单" {
						return p36Err("ElementFromPoint got %q hr=0x%x", r.hitName, uint32(r.hitHR))
					}
					if r.setFocusHR >= 0 {
						return p36Err("read-only SetFocus succeeded unexpectedly hr=0x%x", uint32(r.setFocusHR))
					}
					// On a non-input isolated desktop OS foreground window is not assigned, so system
					// GetFocusedElement resolves to the desktop root; focus itself is verified via
					// per-node HasKeyboardFocus property reads above and FragmentRoot.GetFocus in ABI tests.
					t.Logf("P36 isolated-desktop GetFocusedElement observation: name=%q hr=0x%x (HasKeyboardFocus on focused custom node verified)", r.focElemName, uint32(r.focHR))
					return nil
				}, next)
			},

			// 3. Privacy & native EDIT non-duplication via walker subtree and FindAll.
			func(next func(error)) {
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) p36TreePrivacyRes {
					r := p36TreePrivacyRes{}
					rootElem, hr := win32.UIAClientElementFromHandle(auto, hwnd)
					if hr < 0 {
						r.err = p36Err("EFH failed")
						return r
					}
					defer win32.UIAClientRelease(rootElem)
					walker, _ := win32.UIAClientGetTreeWalker(auto, 0)
					if walker == 0 {
						r.err = p36Err("walker nil")
						return r
					}
					defer win32.UIAClientRelease(walker)
					names, _, err := p36WalkerCollectAll(walker, rootElem, 256)
					if err != nil {
						r.err = err
						return r
					}
					r.totalWalkerN = len(names)
					for _, nm := range names {
						if customLabels[nm] {
							r.customLabelWalkerHits++
						}
						if nm == "伪造原生副本" {
							r.fakeNativeFound = true
						}
						if strings.Contains(nm, "SecretBody") || strings.Contains(nm, "Pass999") || strings.Contains(nm, "机密") || strings.Contains(nm, "超密") {
							r.secretLeak = true
						}
					}
					cond, hc := win32.UIAClientCreateTrueCondition(auto)
					if hc < 0 || cond == 0 {
						r.err = p36Err("CreateTrueCondition failed")
						return r
					}
					defer win32.UIAClientRelease(cond)
					arr, hf := win32.UIAClientFindAll(rootElem, win32.UIATreeScopeDescendants, cond)
					if hf < 0 || arr == 0 {
						r.err = p36Err("FindAll failed hr=0x%x", uint32(hf))
						return r
					}
					defer win32.UIAClientRelease(arr)
					n, _ := win32.UIAClientElementArrayLength(arr)
					r.totalFindAll = int(n)
					for i := int32(0); i < n; i++ {
						el, he := win32.UIAClientElementArrayAt(arr, i)
						if he < 0 || el == 0 {
							continue
						}
						nm, _ := p36NameOfElem(el)
						if customLabels[nm] {
							r.findAllCustomLabelHits++
						}
						if nm == "伪造原生副本" || strings.Contains(nm, "SecretBody") || strings.Contains(nm, "Pass999") || strings.Contains(nm, "机密") {
							r.secretLeak = true
						}
						win32.UIAClientRelease(el)
					}
					return r
				}, func(r p36TreePrivacyRes, ok bool) error {
					if !ok || r.err != nil {
						return p36Err("privacy step failed ok=%v err=%v", ok, r.err)
					}
					t.Logf("P36 privacy counts: walker custom label hits=%d (total walker subtree nodes=%d), FindAll custom label hits=%d (total FindAll=%d)",
						r.customLabelWalkerHits, r.totalWalkerN, r.findAllCustomLabelHits, r.totalFindAll)
					if r.customLabelWalkerHits != 5 || r.findAllCustomLabelHits != 5 {
						return p36Err("expected exactly 5 custom named nodes once each, walker=%d findAll=%d",
							r.customLabelWalkerHits, r.findAllCustomLabelHits)
					}
					if r.secretLeak || r.fakeNativeFound {
						return p36Err("privacy or native-duplication failure: secretLeak=%v fake=%v", r.secretLeak, r.fakeNativeFound)
					}
					return nil
				}, next)
			},

			// 3b. Focus moves via MoveFocus among buttons; client observes HasKeyboardFocus update.
			func(next func(error)) {
				// Focus button A via real click on A rect first.
				win32.SetFocus(hwnd)
				rA := v.rects[p36WBtnA]
				lp := uintptr(uint32((rA.Left+rA.Right)/2)&0xffff | (uint32((rA.Top+rA.Bottom)/2)&0xffff)<<16)
				win32.Send(hwnd, 0x0201, 1, lp)
				win32.Send(hwnd, 0x0202, 0, lp)
				p36DrawNow(w)
				type faRes struct {
					aFoc, bFoc bool
				}
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) faRes {
					rootElem, hr := win32.UIAClientElementFromHandle(auto, hwnd)
					if hr < 0 {
						return faRes{}
					}
					defer win32.UIAClientRelease(rootElem)
					walker, _ := win32.UIAClientGetTreeWalker(auto, 0)
					if walker == 0 {
						return faRes{}
					}
					defer win32.UIAClientRelease(walker)
					g, _ := p36WalkerChildByName(walker, rootElem, "导航分组")
					if g == 0 {
						return faRes{}
					}
					defer win32.UIAClientRelease(g)
					aEl, _ := p36WalkerChildByName(walker, g, "保存草稿")
					bEl, _ := p36WalkerChildByName(walker, g, "提交订单")
					var af, bf bool
					if aEl != 0 {
						_, af = readBoolProp(aEl, win32.UIAPropertyHasKeyboardFocus)
						win32.UIAClientRelease(aEl)
					}
					if bEl != 0 {
						_, bf = readBoolProp(bEl, win32.UIAPropertyHasKeyboardFocus)
						win32.UIAClientRelease(bEl)
					}
					return faRes{aFoc: af, bFoc: bf}
				}, func(r faRes, ok bool) error {
					if !ok || !r.aFoc || r.bFoc {
						return p36Err("HasKeyboardFocus did not follow focus move to A: a=%v b=%v ok=%v", r.aFoc, r.bFoc, ok)
					}
					return nil
				}, next)
			},
			// 4a. Overlay occludes button A.
			func(next func(error)) {
				rA := v.rects[p36WBtnA]
				ovR := gfx.Rect{Left: rA.Left - 2, Top: rA.Top - 2, Right: rA.Right + 2, Bottom: rA.Bottom + 2}
				if !w.OpenOverlay(p36WBtnB, &p36OccOverlay{r: ovR}) {
					next(p36Err("OpenOverlay failed"))
					return
				}
				p36DrawNow(w)
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) []string {
					return p36GroupButtonNamesClient(auto, hwnd)
				}, func(names []string, ok bool) error {
					if !ok || !slices.Equal(names, []string{"提交订单", "不可用动作"}) {
						return p36Err("occluded group children mismatch: %v", names)
					}
					w.CloseOverlay()
					p36DrawNow(w)
					return nil
				}, next)
			},
			// 4b. Overlay closed -> button A restored.
			func(next func(error)) {
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) []string {
					return p36GroupButtonNamesClient(auto, hwnd)
				}, func(names []string, ok bool) error {
					if !ok || !slices.Equal(names, []string{"保存草稿", "提交订单", "不可用动作"}) {
						return p36Err("nodes not restored after overlay close: %v", names)
					}
					return nil
				}, next)
			},

			// 5a. Hide -> held proxy late queries fail safely without blocking.
			func(next func(error)) {
				w.Hide()
				if _, ok := w.AccessibilitySnapshot(); ok {
					next(p36Err("hidden window still exposes snapshot"))
					return
				}
				type hideRes struct {
					propHR  int32
					childHR int32
					hasKid  bool
				}
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) hideRes {
					r := hideRes{}
					_, _, r.propHR = win32.UIAClientPropertyNameString(heldRoot, win32.UIAPropertyName)
					walker, _ := win32.UIAClientGetTreeWalker(auto, 0)
					if walker != 0 {
						el, hc := win32.UIAClientWalkerFirstChild(walker, heldRoot)
						r.childHR, r.hasKid = hc, el != 0
						if el != 0 {
							win32.UIAClientRelease(el)
						}
						win32.UIAClientRelease(walker)
					}
					return r
				}, func(r hideRes, ok bool) error {
					t.Logf("P36 hidden held-proxy queries: propHR=0x%x childHR=0x%x hasKid=%v", uint32(r.propHR), uint32(r.childHR), r.hasKid)
					if !ok {
						return p36Err("hidden held-proxy query timed out")
					}
					if r.propHR >= 0 && r.childHR >= 0 && r.hasKid {
						return p36Err("hidden provider still returned valid child and property")
					}
					return nil
				}, next)
			},
			// 5b. Show -> fresh queries restore custom tree.
			func(next func(error)) {
				w.Show()
				win32.Activate(hwnd)
				win32.SetFocus(hwnd)
				p36DrawNow(w)
				if _, ok := w.AccessibilitySnapshot(); !ok {
					next(p36Err("snapshot did not recover after Show"))
					return
				}
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) []string {
					rootElem, hr := win32.UIAClientElementFromHandle(auto, hwnd)
					if hr < 0 {
						return nil
					}
					defer win32.UIAClientRelease(rootElem)
					walker, _ := win32.UIAClientGetTreeWalker(auto, 0)
					if walker == 0 {
						return nil
					}
					defer win32.UIAClientRelease(walker)
					_, _ = p36WalkerChildrenNames(walker, rootElem)
					// Find custom group and clipped under root by name.
					g, _ := p36WalkerChildByName(walker, rootElem, "导航分组")
					c, _ := p36WalkerChildByName(walker, rootElem, "半高裁剪项")
					if g == 0 || c == 0 {
						if g != 0 {
							win32.UIAClientRelease(g)
						}
						if c != 0 {
							win32.UIAClientRelease(c)
						}
						return nil
					}
					win32.UIAClientRelease(g)
					win32.UIAClientRelease(c)
					return []string{"导航分组", "半高裁剪项"}
				}, func(names []string, ok bool) error {
					if !ok || !slices.Equal(names, []string{"导航分组", "半高裁剪项"}) {
						return p36Err("root custom children after Show wrong: %v", names)
					}
					return nil
				}, next)
			},
		}
		p36RunSteps(w, steps, func(err error) {
			flowErr = err
			w.Close()
		})
		return nil
	})
	if err != nil && flowErr == nil {
		t.Fatalf("host.Run error: %v", err)
	}
	if flowErr != nil {
		t.Fatal(flowErr)
	}

	type lateRes struct {
		hrName, hrID int32
		relN         uintptr
	}
	ch := make(chan lateRes, 1)
	client.cmds <- func(auto uintptr) {
		_ = auto
		lr := lateRes{}
		_, _, lr.hrName = win32.UIAClientPropertyNameString(heldRoot, win32.UIAPropertyName)
		saOut, hrID := win32.UIAClientGetRuntimeID(heldRoot)
		lr.hrID = hrID
		if saOut != 0 {
			win32.SafeArrayDestroyHandle(saOut)
		}
		lr.relN = win32.UIAClientRelease(heldRoot)
		ch <- lr
	}
	select {
	case lr := <-ch:
		t.Logf("P36 late queries after destroy: nameHR=0x%x idHR=0x%x releaseRefs=%d", uint32(lr.hrName), uint32(lr.hrID), lr.relN)
		if lr.hrName >= 0 && lr.hrID >= 0 {
			t.Fatalf("late queries after window destroy unexpectedly succeeded: nameHR=0x%x idHR=0x%x", uint32(lr.hrName), uint32(lr.hrID))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("late COM queries after window destroy blocked > 10s")
	}

	deadline := time.Now().Add(3 * time.Second)
	for (win32.LiveSimpleProviderCount() != baseLive || win32.LiveUIAProxyCount() != baseProxies) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if win32.LiveSimpleProviderCount() != baseLive || win32.LiveUIAProxyCount() != baseProxies {
		t.Fatalf("provider/proxy counts not baseline: root=%d(want %d) proxies=%d(want %d)",
			win32.LiveSimpleProviderCount(), baseLive, win32.LiveUIAProxyCount(), baseProxies)
	}
}

// Client-thread helper: open root, locate custom group by name, enumerate its children names.
func p36GroupButtonNamesClient(auto uintptr, hwnd uintptr) []string {
	rootElem, hr := win32.UIAClientElementFromHandle(auto, hwnd)
	if hr < 0 || rootElem == 0 {
		return nil
	}
	defer win32.UIAClientRelease(rootElem)
	walker, whr := win32.UIAClientGetTreeWalker(auto, 0)
	if whr < 0 || walker == 0 {
		return nil
	}
	defer win32.UIAClientRelease(walker)
	g, gErr := p36WalkerChildByName(walker, rootElem, "导航分组")
	if gErr != nil || g == 0 {
		return nil
	}
	defer win32.UIAClientRelease(g)
	names, nErr := p36WalkerChildrenNames(walker, g)
	if nErr != nil {
		return nil
	}
	return names
}

func mustSnapshot(t *testing.T, w *host.Window) host.AccessibilitySnapshot {
	t.Helper()
	s, ok := w.AccessibilitySnapshot()
	if !ok {
		t.Fatal("expected accessibility snapshot")
	}
	return s
}
