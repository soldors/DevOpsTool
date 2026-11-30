package main

// modal_windows.go · 自绘 GDI+ 输入/强确认弹窗（含原生 EDIT 输入行）。

import (
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

type modalKind uint8

const (
	modalInput modalKind = iota + 1
	modalStrong
	modalSearch
	modalProgress
)

type modalDialog struct {
	hwnd          uintptr
	edit          uintptr
	open          bool
	kind          modalKind
	title         string
	subtitle      string
	checkLabel    string
	checked       bool
	preview       string
	dangerHint    string
	okLabel       string
	okRect        wapi.RECT
	noRect        wapi.RECT
	checkRect     wapi.RECT
	hover         int
	altLabel      string
	altRect       wapi.RECT
	onAlt         func(value string)
	require       string
	onOK          func(value string, checked bool)
	searchHits    []searchHit
	searchSel     int
	searchBusy    bool
	searchNode    *explorerNode
	searchTimer   *time.Timer
	searchRects   []wapi.RECT
	searchFilters [3]bool
	chipRects     [3]wapi.RECT
	progressDone  int
	progressSkip  int
	progressErr   string
	onCancel      func()
}

var (
	comctl32     = windows.NewLazySystemDLL("comctl32.dll")
	editSubclass = comctl32.NewProc("SetWindowSubclass")
	defSubclass  = comctl32.NewProc("DefSubclassProc")
	modalOwners  sync.Map
	modalClass   = "OpsToolModalV27"
	modalOnce    sync.Once
	modalOK      bool
)

func ensureModalClass(instance uintptr) bool {
	modalOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(modalClass)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{CbSize: uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})), Style: 0x0008,
			LpfnWndProc: syscall.NewCallback(modalProc), HInstance: instance,
			LpszClassName: uintptr(unsafe.Pointer(name))}
		if atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			modalOK = true
		}
	})
	return modalOK
}

func (d *nativeWindow) showModal(kind modalKind, title, subtitle, value, checkLabel string, checked bool, preview, require, okLabel string, onOK func(string, bool)) {
	if d == nil || d.hwnd == 0 || !ensureModalClass(d.instance) {
		return
	}
	d.closeModal()
	width := d.px(460)
	height := d.px(300)
	if kind == modalStrong {
		height = d.px(330)
	}
	if kind == modalSearch {
		width, height = d.px(760), d.px(520)
	}
	if kind == modalProgress {
		width, height = d.px(560), d.px(320)
	}
	var main wapi.RECT
	wapi.GetWindowRect(d.hwnd, &main)
	x := main.Left + (main.Right-main.Left-width)/2
	y := main.Top + (main.Bottom-main.Top-height)/2
	hwnd := wapi.CreateWindowEx(0x00000008|0x00000080, modalClass, "", 0x80000000|0x04000000,
		x, y, width, height, d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	module := wapi.GetModuleHandleW("")
	editY := int32(d.px(104))
	if kind == modalSearch {
		editY = d.px(74)
	}
	edit := wapi.CreateWindowEx(0x00000200 /*WS_EX_CLIENTEDGE*/, "EDIT", "",
		0x50000000|0x0004 /*WS_CHILD|WS_VISIBLE|ES_AUTOHSCROLL*/, d.px(24), editY,
		width-d.px(48), d.px(28), hwnd, 0, module, 0)
	if edit != 0 {
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(value))))
		wapi.SendMessageW(edit, 0x00B1, 0, ^uintptr(0))
	}
	d.modal = modalDialog{hwnd: hwnd, edit: edit, open: true, kind: kind, title: title, subtitle: subtitle,
		checkLabel: checkLabel, checked: checked, preview: preview, require: require, okLabel: okLabel, onOK: onOK}
	if kind == modalSearch {
		d.modal.okLabel = "打开"
		d.modal.searchFilters = [3]bool{true, true, true}
	}
	modalOwners.Store(hwnd, d)
	applyPopupRegion(hwnd, width, height, d.px(10))
	showWindowNative.Call(hwnd, 5)
	if edit != 0 {
		editSubclass.Call(edit, syscall.NewCallback(modalEditProc), 1, hwnd)
		wapi.SetFocus(edit)
	}
	invalidate(hwnd)
}

func mustUTF16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func (d *nativeWindow) closeModal() {
	if d.modal.hwnd != 0 {
		hwnd := d.modal.hwnd
		d.modal = modalDialog{}
		modalOwners.Delete(hwnd)
		compPostMessage.Call(hwnd, 0x0010, 0, 0)
	}
}

func (d *nativeWindow) modalValue() string {
	if d.modal.edit == 0 {
		return ""
	}
	n := int(wapi.SendMessageW(d.modal.edit, 0x000E, 0, 0))
	if n <= 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	wapi.SendMessageW(d.modal.edit, 0x000D, uintptr(n+1), uintptr(unsafe.Pointer(&buf[0])))
	return windows.UTF16ToString(buf)
}

func (d *nativeWindow) paintModal(dc uintptr) {
	m := &d.modal
	if !m.open {
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	r := box(0, 0, d.px(460), d.px(300))
	if m.kind == modalStrong {
		r = box(0, 0, d.px(460), d.px(330))
	}
	if m.kind == modalSearch {
		r = box(0, 0, d.px(760), d.px(520))
	}
	p.fillRect(dc, r, pal.Surface)
	aaFillRoundRect(dc, p, r, px(10), pal.Surface)
	aaStrokeRoundRect(dc, p, r, px(10), pal.Border, 1)
	p.textLeft(dc, box(px(24), px(18), r.Right-px(48), px(24)), p.panelTitle, pal.Text, m.title)
	p.textLeft(dc, box(px(24), px(48), r.Right-px(48), px(20)), p.status, pal.Text3, m.subtitle)
	if m.kind != modalSearch {
		p.textLeft(dc, box(px(24), px(80), r.Right-px(48), px(18)), p.status, pal.Text2, "对象名称")
	}
	if m.checkLabel != "" {
		m.checkRect = box(px(24), px(144), r.Right-px(48), px(22))
		boxR := box(px(24), px(148), px(14), px(14))
		aaStrokeRoundRect(dc, p, boxR, px(3), pal.BorderStrong, 1)
		if m.checked {
			aaFillRoundRect(dc, p, box(boxR.Left+px(3), boxR.Top+px(3), px(8), px(8)), px(2), pal.Accent)
		}
		p.textLeft(dc, box(px(46), px(144), r.Right-px(70), px(22)), p.body, pal.Text2, m.checkLabel)
	}
	if m.preview != "" {
		py := px(174)
		p.roundRect(dc, box(px(20), py, r.Right-px(40), px(74)), px(6), blendColor(pal.Surface, pal.Text3, 0.06))
		p.textLeft(dc, box(px(28), py+px(6), r.Right-px(56), px(18)), p.status, pal.Text3, "即将执行")
		p.textLeft(dc, box(px(28), py+px(26), r.Right-px(56), px(40)), p.tableMono, pal.Text2, truncateStr(m.preview, 90))
	}
	btnY := r.Bottom - px(52)
	m.okRect = box(r.Right-px(24)-px(120), btnY, px(120), px(34))
	m.noRect = box(m.okRect.Left-px(10)-px(88), btnY, px(88), px(34))
	if m.altLabel != "" {
		m.altRect = box(m.noRect.Left-px(8)-px(120), btnY, px(120), px(34))
		if m.hover == 2 {
			aaFillRoundRect(dc, p, m.altRect, px(7), pal.Surface2)
		}
		aaStrokeRoundRect(dc, p, m.altRect, px(7), pal.Border, 1)
		p.textCenter(dc, m.altRect, p.bodyStrong, pal.Text2, m.altLabel)
	}
	if m.hover == 0 {
		aaFillRoundRect(dc, p, m.noRect, px(7), pal.Surface2)
	}
	aaStrokeRoundRect(dc, p, m.noRect, px(7), pal.Border, 1)
	p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消")
	okColor := pal.Accent
	enabled := true
	if m.kind == modalStrong {
		okColor = pal.RedHard
		enabled = strongNameMatches(d.modalValue(), m.require)
		if !enabled {
			okColor = blendColor(pal.RedHard, pal.Surface, 0.55)
		}
	}
	if m.hover == 1 && enabled {
		okColor = blendColor(okColor, pal.Surface, 0.12)
	}
	aaFillRoundRect(dc, p, m.okRect, px(7), okColor)
	p.textCenter(dc, m.okRect, p.bodyStrong, rgb(255, 255, 255), m.okLabel)
	if m.kind == modalStrong {
		hint := "请输入对象名称 \"" + m.require + "\" 以确认"
		ink := pal.Text3
		if enabled {
			hint = "名称匹配，可以执行"
			ink = rgb(0x16, 0xA3, 0x4A)
		}
		p.textLeft(dc, box(px(24), btnY-px(24), r.Right-px(48), px(20)), p.status, ink, hint)
	}
}

func modalProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x000F:
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := compBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			popupPaintBuffered(hwnd, dc, d.px(460), d.px(330), func(mem uintptr) { d.paintModal(mem) })
		}
		compEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0200:
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			hover := -1
			if d.modal.kind == modalProgress {
				if inside(d.modal.noRect, x, y) {
					hover = 0
				}
			} else if inside(d.modal.okRect, x, y) {
				hover = 1
			} else if inside(d.modal.noRect, x, y) {
				hover = 0
			} else if d.modal.altLabel != "" && inside(d.modal.altRect, x, y) {
				hover = 2
			}
			if hover != d.modal.hover {
				d.modal.hover = hover
				invalidatePopup(hwnd, nil)
			}
		}
		return 0
	case 0x0202:
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if d.modal.kind == modalSearch {
				for i, chip := range d.modal.chipRects {
					if inside(chip, x, y) {
						d.modal.searchFilters[i] = !d.modal.searchFilters[i]
						d.runGlobalSearch()
						invalidatePopup(hwnd, nil)
						return 0
					}
				}
				for i, rect := range d.modal.searchRects {
					if inside(rect, x, y) {
						if d.modal.searchSel == i {
							d.modalAccept()
						} else {
							d.modal.searchSel = i
							invalidatePopup(hwnd, nil)
						}
						return 0
					}
				}
			}
			if inside(d.modal.checkRect, x, y) && d.modal.checkLabel != "" {
				d.modal.checked = !d.modal.checked
				invalidatePopup(hwnd, nil)
				return 0
			}
			if d.modal.kind == modalProgress {
				if d.modal.onCancel != nil {
					d.modal.onCancel()
				}
				d.closeModal()
				return 0
			}
			if d.modal.hover == 0 {
				d.closeModal()
			} else if d.modal.hover == 1 {
				d.modalAccept()
			} else if d.modal.hover == 2 && d.modal.onAlt != nil {
				alt := d.modal.onAlt
				value := d.modalValue()
				d.closeModal()
				alt(value)
			}
		}
		return 0
	case 0x0002:
		releasePopupBuffer(hwnd)
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func modalEditProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	if msg == 0x0100 {
		switch wParam {
		case 0x0D:
			if d, ok := modalOwners.Load(ref); ok {
				if nw, _ := d.(*nativeWindow); nw != nil {
					nw.modalAccept()
				}
			}
			return 0
		case 0x1B:
			if d, ok := modalOwners.Load(ref); ok {
				if nw, _ := d.(*nativeWindow); nw != nil {
					nw.closeModal()
				}
			}
			return 0
		}
	}
	if msg == 0x0300 { // WM_CHAR
		if d, ok := modalOwners.Load(ref); ok {
			if nw, _ := d.(*nativeWindow); nw != nil {
				if nw.modal.kind == modalSearch {
					nw.scheduleGlobalSearch()
				} else {
					invalidatePopup(nw.modal.hwnd, nil)
				}
			}
		}
	}
	if msg == 0x0100 { // WM_KEYDOWN：搜索列表上下/回车
		if d, ok := modalOwners.Load(ref); ok {
			if nw, _ := d.(*nativeWindow); nw != nil && nw.modal.kind == modalSearch {
				switch wParam {
				case 0x26:
					if nw.modal.searchSel > 0 {
						nw.modal.searchSel--
						invalidatePopup(nw.modal.hwnd, nil)
					}
					return 0
				case 0x28:
					if nw.modal.searchSel < len(nw.modal.searchHits)-1 {
						nw.modal.searchSel++
						invalidatePopup(nw.modal.hwnd, nil)
					}
					return 0
				}
			}
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (d *nativeWindow) modalAccept() {
	m := d.modal
	if !m.open {
		return
	}
	value := d.modalValue()
	if m.kind == modalStrong && !strongNameMatches(value, m.require) {
		return
	}
	if m.kind == modalSearch {
		if m.searchSel >= 0 && m.searchSel < len(m.searchHits) {
			hit := m.searchHits[m.searchSel]
			d.closeModal()
			d.openDependencyTarget(hit.Qualified)
		}
		return
	}
	d.closeModal()
	if m.onOK != nil {
		m.onOK(value, m.checked)
	}
}

// strongNameMatches 强确认输入必须与对象名完全一致。
func strongNameMatches(value, require string) bool {
	return require != "" && value == require
}
