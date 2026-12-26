package main

import (
	"fmt"
	"strings"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"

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
	envID   string
	edit    uintptr
	err     string
	cancelR wapi.RECT
	saveR   wapi.RECT
	editR   wapi.RECT
}

func (d *nativeWindow) apiEnvBulkLayout() (editR, cancelR, saveR wapi.RECT) {
	w, h := d.modal.width, d.modal.height
	if w == 0 || h == 0 {
		w, h = d.px(640), d.px(480)
	}
	px := d.px
	editR = box(px(24), px(94), w-px(48), h-px(190))
	cancelR = box(w-px(24)-px(76)-px(8)-px(104), h-px(50), px(76), px(30))
	saveR = box(w-px(24)-px(104), h-px(50), px(104), px(30))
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
	st := &apiEnvBulkModalState{envID: env.id}
	ok := d.openModalFrame(modalAPIEnvBulk, "批量编辑环境变量", d.px(640), d.px(480), func() {
		d.modal.apiEnvBulk = st
		editR, _, _ := d.apiEnvBulkLayout()
		st.editR = editR
		st.edit = d.createFlatMultilineEdit(d.modal.hwnd, xcc.WS_VSCROLL, flatEditCode)
		if st.edit != 0 {
			d.layoutFlatMultiLineEdit(st.edit, editR)
			wapi.SendMessageW(st.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
			setEditCue(st.edit, "每行一个变量，例如：\nBASE_URL=https://api.example.com")
		}
	})
	return ok
}

func (d *nativeWindow) apiEnvBulkClick(x, y int32) bool {
	st := d.modal.apiEnvBulk
	if st == nil {
		return false
	}
	_, cancelR, saveR := d.apiEnvBulkLayout()
	if inside(cancelR, x, y) {
		d.closeModal()
		return true
	}
	if inside(saveR, x, y) {
		text := ""
		if st.edit != 0 {
			text = nativeEditText(st.edit)
		}
		if err := d.applyBulkEnvText(st.envID, text); err != nil {
			st.err = err.Error()
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
		d.closeModal()
		d.setToast("环境变量已批量更新（受保护变量已保留）")
		d.invalidate()
		return true
	}
	return false
}

func (d *nativeWindow) paintAPIEnvBulkModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	st := d.modal.apiEnvBulk
	if st == nil {
		return
	}
	editR, cancelR, saveR := d.apiEnvBulkLayout()
	p.textLeft(dc, box(px(24), px(14), r.Right-px(60), px(30)), p.panelTitle, pal.Text, "批量编辑环境变量")
	p.textLeft(dc, box(px(24), px(46), r.Right-px(48), px(20)), p.status, pal.Text2, "每行 KEY=VALUE；# 开头为注释。")
	p.textLeft(dc, box(px(24), px(66), r.Right-px(48), px(20)), p.status, pal.Text3, "受保护变量（Secret）不在此处展示且保存时自动保留，不会被误删。")
	d.paintModalFieldShell(dc, editR, false, px)
	if st.err != "" {
		p.textLeft(dc, box(px(24), r.Bottom-px(86), r.Right-px(48), px(28)), p.status, d.painter.col().Danger, st.err)
	}
	d.drawAPIGhostButton(dc, cancelR, "取消", apiGhostButtonStyle{hover: d.hoverIn(cancelR)})
	aaFillRoundRect(dc, p, saveR, px(6), d.painter.col().Primary)
	p.textCenter(dc, saveR, p.bodyStrong, d.painter.col().PrimaryText, "保存")
}
