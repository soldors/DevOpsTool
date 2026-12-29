package main

import (
	"fmt"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"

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
	editor  host.Edit
	ready   bool
	editR   gfx.Rect
	editIn  gfx.Rect
	cancelR gfx.Rect
	saveR   gfx.Rect
	err     string
	font    uintptr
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
	st := &apiEnvBulkModalState{
		d: d, envID: env.id,
		editor: host.Edit{
			Multiline: true, Monospace: true,
			Placeholder: "每行一个变量，例如：\nBASE_URL=https://api.example.com",
			Value:       strings.Join(lines, "\r\n"),
		},
	}
	st.editor.RequestFocus()
	if !d.openWinUIModal(modalAPIEnvBulk, "批量编辑环境变量", 640, 480, st, nil) {
		return false
	}
	d.modal.apiEnvBulk = st
	return true
}

func (st *apiEnvBulkModalState) Draw(f *host.Frame) {
	b, px, c := f.Bounds, f.Px, f.Theme
	st.editR, st.editIn, st.cancelR, st.saveR = apiEnvBulkLayoutFor(b, px)
	st.font = f.Fonts.Font(gfx.FontMono).Primary

	f.Text(dialogBox(b.Left+px(24), b.Top+px(8), b.Right-b.Left-px(48), px(20)), gfx.FontSub, c.Muted,
		"每行 KEY=VALUE；# 开头为注释。", gfx.AlignLeft)
	f.Text(dialogBox(b.Left+px(24), b.Top+px(28), b.Right-b.Left-px(48), px(20)), gfx.FontSub, c.Muted,
		"受保护变量（Secret）不在此处展示且保存时自动保留，不会被误删。", gfx.AlignLeft)

	state, err := f.Edit(f.ID(3), &st.editor, st.editIn, f.Bounds)
	st.ready = err == nil && st.editIn.Bottom > st.editIn.Top && st.editIn.Right > st.editIn.Left
	edge := c.Border
	if state.Focused {
		edge = c.Accent
	}
	widget.Panel(f, st.editR, px(6), edge, c.Search)

	msg, style := st.err, widget.Primary
	if !st.ready {
		msg, style = "编辑器不可用，环境变量未更改。请关闭后重新打开。", widget.Disabled
	}
	if msg != "" {
		f.Text(dialogBox(b.Left+px(24), b.Bottom-px(86), b.Right-b.Left-px(48), px(28)), gfx.FontSub, c.Danger,
			msg, gfx.AlignLeft)
	}
	dialogButton(f, apiEnvBulkCancel, st.cancelR, "取消", 0)
	dialogButton(f, apiEnvBulkSave, st.saveR, "保存", style)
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
		// An unavailable editor must never be interpreted as an empty draft.
		if !st.ready {
			return
		}
		if err := d.applyBulkEnvText(st.envID, st.editor.Value); err != nil {
			st.err = err.Error()
			st.editor.RequestFocus()
			w.Invalidate()
			return
		}
		d.closeModal()
		d.setToast("环境变量已批量更新（受保护变量已保留）")
		d.invalidate()
	}
}
