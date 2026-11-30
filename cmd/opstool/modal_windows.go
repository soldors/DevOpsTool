package main

// modal_windows.go · 自绘 GDI+ 输入/强确认弹窗（含原生 EDIT 输入行）。

import (
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/core/datatransfer"
)

type modalKind uint8

const (
	modalInput modalKind = iota + 1
	modalStrong
	modalSearch
	modalProgress
	modalWizard
	modalExport
)

type modalDialog struct {
	hwnd                     uintptr
	edit                     uintptr
	open                     bool
	kind                     modalKind
	title                    string
	subtitle                 string
	checkLabel               string
	checked                  bool
	preview                  string
	dangerHint               string
	okLabel                  string
	okRect                   wapi.RECT
	noRect                   wapi.RECT
	checkRect                wapi.RECT
	hover                    int
	altLabel                 string
	altRect                  wapi.RECT
	onAlt                    func(value string)
	require                  string
	onOK                     func(value string, checked bool)
	searchHits               []searchHit
	searchSel                int
	searchBusy               bool
	searchNode               *explorerNode
	searchTimer              *time.Timer
	searchRects              []wapi.RECT
	searchFilters            [3]bool
	chipRects                [3]wapi.RECT
	wizardTypeRects          []wapi.RECT
	wizardTargets            []string
	wizardRename             int
	wizardMap                []int
	wizardAppend             bool
	exportNode               *explorerNode
	exportFormat             string
	exportLimit              int
	exportBOM                bool
	exportDelim              rune
	exportCSVNull            bool
	exportDialect            string
	exportBatch              int
	exportDDL                bool
	exportBusy               bool
	exportDone               int
	progressDone             int
	progressSkip             int
	progressErr              string
	onCancel                 func()
	wizardStep               int
	wizardPath               string
	wizardNode               *explorerNode
	wizardHeaders            []string
	wizardPreview            [][]string
	wizardDelim              rune
	wizardEncoding           string
	wizardTotal              int
	wizardErrCount           int
	wizardSheets             []string
	wizardSheet              int
	wizardTypes              []string
	wizardInclude            []bool
	wizardBatch              int
	wizardTx                 bool
	wizardSkip               bool
	wizardClear              bool
	wizardWrite              bool
	wizardPlan               *datatransfer.Plan
	wizardConfirm            *datatransfer.Confirmation
	wizardPhase              datatransfer.ImportPhase
	wizardStaged             int
	wizardCommitted          int
	wizardFailed             int
	wizardUnknown            int
	wizardTerminal           string
	wizardPreviewFingerprint datatransfer.SourceFingerprint
	wizardPreviewSignature   string
	// wizardPreviewTableFingerprint 是用户已确认的目标表结构；空串表示首次预检前尚未展示。
	wizardPreviewTableFingerprint string
	wizardLog                     []string
	wizardBusy                    bool
	wizardLogScroll               int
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
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(modalProc), HInstance: instance,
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
	if kind == modalWizard {
		width, height = d.px(760), d.px(560)
	}
	if kind == modalExport {
		width, height = d.px(480), d.px(560)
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
	if kind == modalWizard {
		editY = d.px(150)
	}
	if kind == modalExport {
		editY = d.px(150)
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
	if kind == modalWizard {
		d.modal.wizardTx = true
		d.modal.wizardBatch = 500
		d.modal.wizardInclude = make([]bool, 0)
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
	case 0x0014:
		return 1
	case 0x0133, 0x0138: // WM_CTLCOLOREDIT / WM_CTLCOLORSTATIC
		if d != nil {
			pal := d.ws()
			setTextColor.Call(wParam, colorRef(pal.Text))
			gdiSetBkColor.Call(wParam, colorRef(pal.Bg))
			return d.modalEditBrush()
		}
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
			if d.modal.kind == modalExport {
				d.handleExportDialogClick(x, y)
				return 0
			}
			if d.modal.kind == modalWizard {
				m := &d.modal
				if m.wizardBusy {
					if inside(m.noRect, x, y) {
						if m.onCancel != nil {
							m.onCancel()
						}
						d.closeModal()
					}
					return 0
				}
				if inside(m.noRect, x, y) {
					d.closeModal()
					return 0
				}
				if inside(m.altRect, x, y) && m.wizardStep > 0 {
					m.wizardStep--
					invalidatePopup(hwnd, nil)
					return 0
				}
				if inside(m.okRect, x, y) {
					if m.wizardStep < 2 {
						m.wizardStep++
					} else {
						d.startWizardImport()
					}
					invalidatePopup(hwnd, nil)
					return 0
				}
				if m.wizardStep == 0 && inside(m.chipRects[0], x, y) {
					d.nextWizardSheet()
					return 0
				}
				if m.wizardStep == 1 {
					if m.wizardRename >= 0 && inside(m.okRect, x, y) {
						if m.wizardRename < len(m.wizardTargets) {
							m.wizardTargets[m.wizardRename] = strings.TrimSpace(d.modalValue())
						}
						m.wizardRename = -1
						invalidatePopup(hwnd, nil)
						return 0
					}
					for i, rect := range m.wizardTypeRects {
						if inside(rect, x, y) && i < len(m.wizardTypes) {
							types := []string{"BIGINT", "DECIMAL(18,4)", "DATE", "DATETIME2", "NVARCHAR(200)", "TEXT"}
							cur := 0
							for k, v := range types {
								if v == m.wizardTypes[i] {
									cur = k
								}
							}
							m.wizardTypes[i] = types[(cur+1)%len(types)]
							invalidatePopup(hwnd, nil)
							return 0
						}
					}
					for i, rect := range m.searchRects {
						if !inside(rect, x, y) {
							continue
						}
						if x < rect.Left+px(18) && i < len(m.wizardInclude) {
							m.wizardInclude[i] = !m.wizardInclude[i]
						} else if m.wizardAppend && i < len(m.wizardMap) {
							next := m.wizardMap[i] + 1
							if next >= len(m.wizardHeaders) {
								next = -1
							}
							m.wizardMap[i] = next
						} else if i < len(m.wizardTargets) {
							m.wizardRename = i
							wapi.SendMessageW(m.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(m.wizardTargets[i]))))
							wapi.SendMessageW(m.edit, 0x00B1, 0, ^uintptr(0))
							d.modal.wizardLog = append(d.modal.wizardLog, "编辑第 "+fmt.Sprint(i+1)+" 列目标名，输入后点击“下一步”保存")
						}
						invalidatePopup(hwnd, nil)
						return 0
					}
				}
				if m.wizardStep == 2 {
					for i, rect := range m.searchRects {
						if inside(rect, x, y) {
							switch i {
							case 0:
								m.wizardTx = !m.wizardTx
							case 1:
								if !m.wizardClear {
									m.wizardClear = true
									m.wizardLog = append(m.wizardLog, "[警示] 已开启导入前清空目标表：请再次点击该开关确认，或关闭后再执行")
								} else if len(m.wizardLog) > 0 && strings.Contains(m.wizardLog[len(m.wizardLog)-1], "再次点击该开关确认") {
									m.wizardLog = append(m.wizardLog, "[确认] 清空目标表已确认")
								} else {
									m.wizardClear = false
								}
							case 2:
								m.wizardWrite = !m.wizardWrite
								if m.wizardWrite {
									m.wizardLog = append(m.wizardLog, "[确认] 已允许本次导入写入目标；普通查询仍保持只读")
								} else {
									m.wizardLog = append(m.wizardLog, "[提示] 已取消写入授权，无法开始导入")
								}
							}
							invalidatePopup(hwnd, nil)
							return 0
						}
					}
					if inside(m.chipRects[0], x, y) {
						switch m.wizardBatch {
						case 500:
							m.wizardBatch = 1000
						case 1000:
							m.wizardBatch = 200
						default:
							m.wizardBatch = 500
						}
						invalidatePopup(hwnd, nil)
						return 0
					}
				}
				return 0
			}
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
	case 0x020A: // WM_MOUSEWHEEL：向导预览滚动
		if d != nil && d.modal.open && d.modal.kind == modalWizard && d.modal.wizardStep == 0 {
			delta := int32(int16(uint16(wParam >> 16)))
			step := -3
			if delta < 0 {
				step = 3
			}
			next := d.modal.wizardLogScroll + step
			if next < 0 {
				next = 0
			}
			if next > max(0, len(d.modal.wizardPreview)-1) {
				next = max(0, len(d.modal.wizardPreview)-1)
			}
			d.modal.wizardLogScroll = next
			invalidatePopup(hwnd, nil)
			return 0
		}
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
			d.openSearchHit(hit)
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

// paintWizard 三步导入向导绘制。
func (d *nativeWindow) paintWizard(dc uintptr, r wapi.RECT, p nativePainter, pal wsPalette, px func(int32) int32) {
	m := &d.modal
	p.textLeft(dc, box(px(24), px(16), r.Right-px(48), px(24)), p.panelTitle, pal.Text, "导入数据向导")
	steps := []string{"1 选择文件", "2 目标与列", "3 批次与执行"}
	x := int32(px(24))
	for i, s := range steps {
		w := textWidth(dc, p.status, s) + px(24)
		chip := box(x, px(48), w, px(24))
		if i == m.wizardStep {
			aaFillRoundRect(dc, p, chip, px(12), pal.AccentSoft)
			p.textCenter(dc, chip, p.status, pal.Accent, s)
		} else {
			p.textCenter(dc, chip, p.status, pal.Text3, s)
		}
		x = chip.Right + px(8)
	}
	contentTop := int32(px(86))
	btnY := r.Bottom - px(52)
	m.okRect = box(r.Right-px(24)-px(110), btnY, px(110), px(32))
	m.noRect = box(m.okRect.Left-px(8)-px(78), btnY, px(78), px(32))
	m.altRect = box(m.noRect.Left-px(8)-px(90), btnY, px(90), px(32))
	switch {
	case m.wizardBusy:
		phase := "预检中"
		switch m.wizardPhase {
		case datatransfer.ImportReading:
			phase = "读取/写入中"
		case datatransfer.ImportCommitting:
			phase = "提交中"
		}
		p.textLeft(dc, box(px(24), contentTop, r.Right-px(48), px(22)), p.body, pal.Text,
			fmt.Sprintf("%s · 读取 %d · 暂存 %d · 提交 %d · 跳过 %d · 失败 %d · 未知 %d",
				phase, m.progressDone, m.wizardStaged, m.wizardCommitted, m.progressSkip, m.wizardFailed, m.wizardUnknown))
		y := contentTop + px(28)
		start := max(0, len(m.wizardLog)-12)
		for _, line := range m.wizardLog[start:] {
			ink := pal.Text2
			if strings.Contains(line, "失败") || strings.Contains(line, "错误") {
				ink = pal.RedHard
			}
			p.textLeft(dc, box(px(24), y, r.Right-px(48), px(18)), p.tableMono, ink, truncateStr(line, 120))
			y += px(18)
			if y > r.Bottom-px(80) {
				break
			}
		}
	case m.wizardStep == 0:
		p.textLeft(dc, box(px(24), contentTop, r.Right-px(48), px(20)), p.body, pal.Text, "文件："+m.wizardPath)
		sheetLabel := "CSV（自动探测）"
		if m.wizardEncoding != "" {
			delim := string(m.wizardDelim)
			if m.wizardDelim == '\t' {
				delim = "TAB"
			}
			sheetLabel = "CSV · " + m.wizardEncoding + " · 分隔符 " + delim
		}
		if len(m.wizardSheets) > 0 {
			sheetLabel = "工作表：" + m.wizardSheets[m.wizardSheet]
		}
		m.chipRects[0] = box(px(24), contentTop+px(26), textWidth(dc, p.status, sheetLabel)+px(20), px(22))
		aaFillRoundRect(dc, p, m.chipRects[0], px(11), pal.Surface2)
		p.textCenter(dc, m.chipRects[0], p.status, pal.Text2, sheetLabel)
		// 预览表格
		gy := contentTop + px(58)
		cols := min(len(m.wizardHeaders), 6)
		if cols > 0 {
			colW := (r.Right - px(48)) / int32(cols)
			for i := 0; i < cols; i++ {
				head := box(px(24)+int32(i)*colW, gy, colW, px(22))
				p.textLeft(dc, head, p.tableHead, pal.Text2, truncateStr(m.wizardHeaders[i], 14))
			}
			gy += px(22)
			maxPreview := int(max(1, (r.Bottom-px(140)-gy)/px(14)))
			scroll := m.wizardLogScroll
			if scroll < 0 {
				scroll = 0
			}
			for ri, row := range m.wizardPreview {
				if ri < scroll {
					continue
				}
				if ri >= 50 || ri-scroll >= maxPreview {
					break
				}
				for i := 0; i < cols; i++ {
					v := ""
					if i < len(row) {
						v = row[i]
					}
					p.textLeft(dc, box(px(24)+int32(i)*colW, gy, colW, px(14)), p.tableMono, pal.Text3, truncateStr(v, 18))
				}
				gy += px(14)
			}
		}
		p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消")
		p.textCenter(dc, m.okRect, p.bodyStrong, rgb(255, 255, 255), "下一步")
		aaFillRoundRect(dc, p, m.okRect, px(7), pal.Accent)
	case m.wizardStep == 1:
		p.textLeft(dc, box(px(24), px(124), px(140), px(18)), p.status, pal.Text3, "目标表名")
		rows := min(len(m.wizardHeaders), 12)
		y := px(190)
		m.searchRects = m.searchRects[:0]
		m.wizardTypeRects = m.wizardTypeRects[:0]
		m.chipRects[1] = box(px(24), y-px(24), r.Right-px(48), px(18))
		for i := 0; i < rows; i++ {
			row := box(px(24), y, r.Right-px(48), px(24))
			if m.wizardInclude[i] {
				aaFillRoundRect(dc, p, box(row.Left, row.Top+px(7), px(12), px(12)), px(3), pal.Accent)
			} else {
				aaStrokeRoundRect(dc, p, box(row.Left, row.Top+px(7), px(12), px(12)), px(3), pal.BorderStrong, 1)
			}
			name := m.wizardHeaders[i]
			if m.wizardAppend && i < len(m.wizardTargets) {
				name = m.wizardTargets[i]
			} else if i < len(m.wizardTargets) {
				name = m.wizardTargets[i]
			}
			p.textLeft(dc, box(row.Left+px(20), row.Top, px(260), px(24)), p.body, pal.Text, name)
			if m.wizardAppend && i < len(m.wizardMap) {
				src := "跳过"
				if m.wizardMap[i] >= 0 && m.wizardMap[i] < len(m.wizardHeaders) {
					src = m.wizardHeaders[m.wizardMap[i]]
				}
				p.textLeft(dc, box(row.Left+px(250), row.Top, px(140), px(24)), p.status, pal.Text3, "← "+src)
			}
			typeR := box(row.Left+px(300), row.Top, px(180), px(24))
			p.textLeft(dc, typeR, p.status, pal.Text2, m.wizardTypes[i])
			m.searchRects = append(m.searchRects, row)
			m.wizardTypeRects = append(m.wizardTypeRects, typeR)
			y += px(26)
		}
		p.textCenter(dc, m.altRect, p.bodyStrong, pal.Text2, "上一步")
		aaStrokeRoundRect(dc, p, m.altRect, px(7), pal.Border, 1)
		p.textCenter(dc, m.okRect, p.bodyStrong, rgb(255, 255, 255), "下一步")
		aaFillRoundRect(dc, p, m.okRect, px(7), pal.Accent)
	case m.wizardStep == 2:
		m.searchRects = m.searchRects[:0]
		toggles := [3]string{
			fmt.Sprintf("完整事务包裹（关闭后仅追加模式可逐批提交）：%v", m.wizardTx),
			fmt.Sprintf("导入前清空目标表：%v", m.wizardClear),
			fmt.Sprintf("允许本次导入写入目标（普通查询仍只读）：%v", m.wizardWrite),
		}
		y := contentTop
		for _, label := range toggles {
			row := box(px(24), y, px(420), px(26))
			m.searchRects = append(m.searchRects, row)
			p.textLeft(dc, row, p.body, pal.Text, label)
			y += px(30)
		}
		if summary := d.wizardTargetSummary(m); summary != "" {
			p.textLeft(dc, box(px(24), y, r.Right-px(48), px(22)), p.status, pal.Text2, "目标："+summary)
			y += px(28)
		}
		p.textLeft(dc, box(px(24), y, px(300), px(24)), p.body, pal.Text, fmt.Sprintf("每批行数：%d（点击切换）", m.wizardBatch))
		m.chipRects[0] = box(px(24), y, px(300), px(24))
		p.textLeft(dc, box(px(24), y+px(34), r.Right-px(48), px(20)), p.status, pal.Text3, "开始后先预检并冻结源文件/表结构；完整事务取消会回滚，逐批提交只用于追加。")
		p.textCenter(dc, m.altRect, p.bodyStrong, pal.Text2, "上一步")
		aaStrokeRoundRect(dc, p, m.altRect, px(7), pal.Border, 1)
		p.textCenter(dc, m.okRect, p.bodyStrong, rgb(255, 255, 255), "开始导入")
		aaFillRoundRect(dc, p, m.okRect, px(7), pal.Accent)
	}
	if m.wizardBusy {
		p.textCenter(dc, m.okRect, p.bodyStrong, pal.Text3, "导入中…")
		aaStrokeRoundRect(dc, p, m.okRect, px(7), pal.Border, 1)
		p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消导入")
		aaStrokeRoundRect(dc, p, m.noRect, px(7), pal.Border, 1)
	}
}
