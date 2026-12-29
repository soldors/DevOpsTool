package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// parseBulkEnvText 解析批量环境变量文本：每行 KEY=VALUE，# 开头为注释。
// 保留值中的 '='，拒绝非法键名与重复键（错误带行号）。
func parseBulkEnvText(text string) ([]apicfg.Variable, error) {
	var out []apicfg.Variable
	seen := map[string]int{}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("第 %d 行：缺少 '='，应为 KEY=VALUE", i+1)
		}
		k = strings.TrimSpace(k)
		if !apiVarKey.MatchString(k) {
			return nil, fmt.Errorf("第 %d 行：变量名无效 %q", i+1, k)
		}
		if first, dup := seen[k]; dup {
			return nil, fmt.Errorf("第 %d 行：变量名重复 %q（首次在第 %d 行）", i+1, k, first)
		}
		seen[k] = i + 1
		out = append(out, apicfg.Variable{Key: k, Value: v})
	}
	return out, nil
}

func mergeBulkEnvVariables(orig, parsed []apicfg.Variable) ([]apicfg.Variable, error) {
	protected := map[string]bool{}
	for _, v := range orig {
		if v.Secret {
			protected[v.Key] = true
		}
	}
	for _, v := range parsed {
		if protected[v.Key] {
			return nil, fmt.Errorf("变量名 %q 已被受保护变量占用，不能批量编辑", v.Key)
		}
	}
	out := append([]apicfg.Variable(nil), parsed...)
	for _, v := range orig {
		if v.Secret {
			out = append(out, v)
		}
	}
	return out, nil
}

func (d *nativeWindow) applyBulkEnvText(envID, text string) error {
	a := &d.app.api
	if a.pending || a.batch.active {
		return fmt.Errorf("请求进行中，请稍后管理环境")
	}
	if a.unavailable != "" {
		return fmt.Errorf("%s", a.unavailable)
	}
	var store *apicfg.Store
	if a.liveMode {
		if d.live == nil || d.live.api == nil || d.live.api.store == nil {
			return fmt.Errorf("环境存储不可用")
		}
		store = d.live.api.store
		if len(store.PendingLegacySecrets()) > 0 {
			return fmt.Errorf("请先迁移旧版受保护变量")
		}
	}
	pos := a.findEnvIndex(envID)
	if pos < 0 || envID != a.activeEnvironmentID() {
		return fmt.Errorf("环境已改变，请重新选择")
	}
	var e apicfg.Environment
	if store != nil {
		var ok bool
		e, ok = store.GetEnvironment(envID)
		if !ok {
			return fmt.Errorf("环境已不存在")
		}
	} else {
		view := a.environments[pos]
		e.ID, e.Name = view.id, view.name
		for _, v := range view.vars {
			e.Variables = append(e.Variables, apicfg.Variable{Key: v.key, Value: v.value, Secret: v.secret, CredentialRef: core.CredentialRef(v.credRef)})
		}
	}
	parsed, err := parseBulkEnvText(text)
	if err != nil {
		return err
	}
	merged, err := mergeBulkEnvVariables(e.Variables, parsed)
	if err != nil {
		return err
	}
	e.Variables = merged
	if store != nil {
		if err := store.SaveEnvironment(e); err != nil {
			return err
		}
	}
	a.environments[pos] = environmentView(e)
	return nil
}

type apiEnvBulkModalState struct {
	d       *nativeWindow
	envID   string
	edit    uintptr
	editR   gfx.Rect
	editIn  gfx.Rect
	cancelR gfx.Rect
	saveR   gfx.Rect
	err     string
	font    uintptr
	theme   gfx.Theme
	cue     string
	child   *host.NativeChild
	draft   string
	parent  uintptr
	brush   uintptr
	compose bool
	dpi     int32
}

const (
	apiEnvBulkCancel host.CommandID = iota + 1
	apiEnvBulkSave
)

func apiEnvBulkLayoutFor(b gfx.Rect, px func(int32) int32) (editR, editIn, cancelR, saveR gfx.Rect) {
	w, h := b.Right-b.Left, b.Bottom
	editR = dialogBox(b.Left+px(24), b.Top+px(56), w-px(48), h-px(190))
	editIn = gfx.Rect{Left: editR.Left + px(6), Top: editR.Top + px(6), Right: editR.Right - px(6), Bottom: editR.Bottom - px(6)}
	cancelR = dialogBox(b.Right-px(24)-px(76)-px(8)-px(104), b.Bottom-px(50), px(76), px(30))
	saveR = dialogBox(b.Right-px(24)-px(104), b.Bottom-px(50), px(104), px(30))
	return
}

func (d *nativeWindow) openAPIEnvBulkEditor() bool {
	a := &d.app.api
	env := a.activeEnvironment()
	if env == nil {
		d.setToast("请先选择环境")
		return false
	}
	if a.pending || a.batch.active {
		d.setToast("请求进行中，请稍后管理环境")
		return false
	}
	var lines []string
	for _, v := range env.vars {
		if !v.secret {
			lines = append(lines, v.key+"="+v.value)
		}
	}
	text := strings.Join(lines, "\n")
	st := &apiEnvBulkModalState{d: d, envID: env.id,
		cue:   "每行一个变量，例如：\nBASE_URL=https://api.example.com",
		draft: strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n"),
		theme: modalTheme(d.app.theme)}
	if !d.openWinUIModal(modalAPIEnvBulk, "批量编辑环境变量", 640, 480, st, nil) {
		return false
	}
	d.modal.apiEnvBulk = st
	if st.edit != 0 {
		wapi.SetFocus(st.edit)
	}
	return true
}

var apiEnvBulkEditStates sync.Map
var apiEnvBulkParentStates sync.Map
var apiEnvBulkEditCallback = syscall.NewCallback(apiEnvBulkEditProc)
var apiEnvBulkParentCallback = syscall.NewCallback(apiEnvBulkParentProc)

func apiEnvBulkEditProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	if value, ok := apiEnvBulkEditStates.Load(hwnd); ok {
		st := value.(*apiEnvBulkModalState)
		switch msg {
		case 0x010D: // WM_IME_STARTCOMPOSITION
			st.compose = true
		case 0x010F: // WM_IME_COMPOSITION: GCS_COMPSTR
			if lParam&8 != 0 {
				st.compose = true
			}
		case 0x010E: // WM_IME_ENDCOMPOSITION
			st.compose = false
		case 0x0100: // WM_KEYDOWN
			if wParam == vkEscape {
				if st.compose {
					cancelNativeIME(hwnd)
					st.compose = false
					return 0
				}
				if d := st.d; d != nil {
					d.closeModal()
				}
				return 0
			}
		}
		if msg == 0x0082 {
			apiEnvBulkEditStates.Delete(hwnd)
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	if msg == 0x000F || msg == 0x0318 { // WM_PAINT / WM_PRINTCLIENT
		if value, ok := apiEnvBulkEditStates.Load(hwnd); ok {
			st := value.(*apiEnvBulkModalState)
			if wapi.GetWindowTextLengthW(hwnd) == 0 {
				dc := wParam
				if msg == 0x000F {
					dc = acquireDC(hwnd)
				}
				if dc != 0 {
					st.paintCue(hwnd, dc)
				}
				if msg == 0x000F {
					freeDC(hwnd, dc)
				}
			}
		}
	}
	return ret
}

func (st *apiEnvBulkModalState) paintCue(hwnd, dc uintptr) {
	if st == nil || st.font == 0 {
		return
	}
	var r wapi.RECT
	if !wapi.GetClientRect(hwnd, &r) {
		return
	}
	pad := int32((int64(2)*int64(st.dpi) + 48) / 96)
	r.Left += pad
	r.Right -= pad
	r.Top += pad
	chars, err := windows.UTF16FromString(st.cue)
	if err != nil || len(chars) <= 1 {
		return
	}
	prev, _, _ := procSelectObject.Call(dc, st.font)
	setBkMode.Call(dc, 1)
	setTextColor.Call(dc, colorRef(uint32(st.theme.Muted)))
	drawClientText.Call(dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1),
		uintptr(unsafe.Pointer(&r)), dtNoPrefix|dtWordBreak)
	if prev != 0 {
		procSelectObject.Call(dc, prev)
	}
	runtime.KeepAlive(chars)
}

func apiEnvBulkParentProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	if msg == 0x0133 || msg == 0x0138 { // WM_CTLCOLOREDIT / WM_CTLCOLORSTATIC
		if value, ok := apiEnvBulkParentStates.Load(hwnd); ok {
			st := value.(*apiEnvBulkModalState)
			if lParam == st.edit {
				setTextColor.Call(wParam, colorRef(uint32(st.theme.Text)))
				gdiSetBkColor.Call(wParam, colorRef(uint32(st.theme.Search)))
				if st.brush == 0 {
					st.brush, _, _ = gdiCreateSolidBr.Call(colorRef(uint32(st.theme.Search)))
				}
				return st.brush
			}
		}
	}
	if msg == 0x0082 { // WM_NCDESTROY
		if value, ok := apiEnvBulkParentStates.Load(hwnd); ok {
			st := value.(*apiEnvBulkModalState)
			if st.brush != 0 {
				procDeleteObject.Call(st.brush)
				st.brush = 0
			}
			apiEnvBulkParentStates.Delete(hwnd)
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (st *apiEnvBulkModalState) nativeChild() *host.NativeChild {
	if st.child != nil {
		return st.child
	}
	st.child = &host.NativeChild{
		Create: func(parent uintptr) (uintptr, error) {
			h := st.d.createFlatMultilineEdit(parent, xcc.WS_VSCROLL, flatEditCode)
			if h == 0 {
				return 0, fmt.Errorf("winui: bulk env edit creation failed")
			}
			st.edit, st.parent = h, parent
			// This window owns its cue painting and host font; keep it out of
			// the shared flatEdits map so main-window DPI refresh cannot
			// rebind it to the main painter's code font.
			flatEdits.Delete(h)
			if st.font != 0 {
				wapi.SendMessageW(h, wmSetFont, st.font, 1)
			}
			wapi.SendMessageW(h, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(st.draft))))
			apiEnvBulkEditStates.Store(h, st)
			if ok, _, _ := editSubclass.Call(h, apiEnvBulkEditCallback, 303, 0); ok == 0 {
				apiEnvBulkEditStates.Delete(h)
				wapi.DestroyWindow(h)
				return 0, fmt.Errorf("winui: bulk env edit subclass failed")
			}
			apiEnvBulkParentStates.Store(parent, st)
			if ok, _, _ := editSubclass.Call(parent, apiEnvBulkParentCallback, 302, 0); ok == 0 {
				apiEnvBulkParentStates.Delete(parent)
				return 0, fmt.Errorf("winui: bulk env parent subclass failed")
			}
			return h, nil
		},
		Layout: func(hwnd uintptr, dpi int32, theme gfx.Theme) {
			st.theme = theme
			st.dpi = dpi
			if st.font != 0 {
				wapi.SendMessageW(hwnd, wmSetFont, st.font, 1)
			}
			r := st.editIn
			moveWindow.Call(hwnd, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 1)
		},
	}
	return st.child
}

func (st *apiEnvBulkModalState) Draw(f *host.Frame) {
	b, px, c := f.Bounds, f.Px, f.Theme
	st.theme = c
	st.editR, st.editIn, st.cancelR, st.saveR = apiEnvBulkLayoutFor(b, px)
	st.font = f.Fonts.Font(gfx.FontMono).Primary

	f.Text(dialogBox(b.Left+px(24), b.Top+px(8), b.Right-b.Left-px(48), px(20)), gfx.FontSub, c.Muted,
		"每行 KEY=VALUE；# 开头为注释。", gfx.AlignLeft)
	f.Text(dialogBox(b.Left+px(24), b.Top+px(28), b.Right-b.Left-px(48), px(20)), gfx.FontSub, c.Muted,
		"受保护变量（Secret）不在此处展示且保存时自动保留，不会被误删。", gfx.AlignLeft)

	state, err := f.MountChild(f.ID(3), st.nativeChild(), st.editIn, f.Bounds)
	edge := c.Border
	if state.Focused {
		edge = c.Accent
	}
	_ = err
	widget.Panel(f, st.editR, px(6), edge, c.Search)

	if st.err != "" {
		f.Text(dialogBox(b.Left+px(24), b.Bottom-px(86), b.Right-b.Left-px(48), px(28)), gfx.FontSub, c.Danger,
			st.err, gfx.AlignLeft)
	}
	dialogButton(f, apiEnvBulkCancel, st.cancelR, "取消", 0)
	dialogButton(f, apiEnvBulkSave, st.saveR, "保存", widget.Primary)
}

func (st *apiEnvBulkModalState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d := st.d
	if d == nil || d.modal.apiEnvBulk != st {
		return
	}
	switch cmd {
	case apiEnvBulkCancel:
		d.closeModal()
	case apiEnvBulkSave:
		text := ""
		if st.edit != 0 {
			text = nativeEditText(st.edit)
		}
		if err := d.applyBulkEnvText(st.envID, text); err != nil {
			st.err = err.Error()
			w.Invalidate()
			w.Post(func() {
				if d.modal.apiEnvBulk == st && st.edit != 0 {
					wapi.SetFocus(st.edit)
				}
			})
			return
		}
		d.closeModal()
		d.setToast("环境变量已批量更新（受保护变量已保留）")
		d.invalidate()
	}
}
