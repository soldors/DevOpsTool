package main

import (
	"fmt"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

type depsModalState struct {
	modalScroll
	d                       *nativeWindow
	refreshR, copyR, closeR gfx.Rect
	epoch                   uint64
}

const (
	depsRefresh host.CommandID = iota + 1
	depsCopy
	depsClose
	depsRowBase host.CommandID = 100
)

func (d *nativeWindow) depsModalTitle() string {
	if d.deps.ForeignKeys {
		return "外键关系 · " + d.deps.Object
	}
	return "依赖关系 · " + d.deps.Object
}

func (d *nativeWindow) depsMarkdown() string {
	var b strings.Builder
	if d.deps.ForeignKeys {
		b.WriteString("## 外键关系 · " + d.deps.Object + "\n\n")
	} else {
		b.WriteString("## 依赖关系 · " + d.deps.Object + "\n\n")
	}
	b.WriteString("### 被谁引用（Referenced By）\n")
	for _, row := range d.deps.ReferencedBy {
		b.WriteString("- " + row.Name + " (" + row.Type + ")\n")
	}
	b.WriteString("\n### 依赖了谁（Depends On）\n")
	for _, row := range d.deps.DependsOn {
		b.WriteString("- " + row.Name + " (" + row.Type + ")\n")
	}
	return b.String()
}

func (d *nativeWindow) openDepsModal() bool {
	title := d.depsModalTitle()
	if m := &d.modal; m.kind == modalDeps && m.winuiWin != nil {
		m.title = title
		m.winuiWin.SetTitle(title)
		m.depsModal.move(0)
		d.invalidateDepsModal()
		return true
	}
	st := &depsModalState{d: d}
	if !d.openWinUIModal(modalDeps, title, 600, 500, st, func() {
		d.deps.Active = false
		d.deps.Loading = false
	}) {
		return false
	}
	d.modal.depsModal = st
	return true
}

func (d *nativeWindow) invalidateDepsModal() {
	if d.modal.kind == modalDeps && d.modal.winuiWin != nil {
		d.modal.winuiWin.Invalidate()
		return
	}
	d.invalidate()
}

func (d *nativeWindow) depsModalRefresh() {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	n := s.explorer.nodes[d.deps.NodeID]
	if n == nil {
		return
	}
	if d.deps.ForeignKeys {
		d.fetchForeignKeyRelations(s, n)
	} else {
		d.fetchDependencies(n)
	}
}

func (st *depsModalState) Draw(f *host.Frame) {
	b, px, c, state := f.Bounds, f.Px, f.Theme, &st.d.deps
	st.epoch = state.epoch
	st.refreshR, st.copyR, st.closeR = dialogFooter(f, px(78), px(148))
	status := fmt.Sprintf("被引用 %d · 依赖 %d", len(state.ReferencedBy), len(state.DependsOn))
	var style widget.Style
	if state.Loading {
		status = "正在读取…"
		style = widget.Disabled
	}
	dialogButton(f, depsRefresh, st.refreshR, "刷新", style)
	dialogButton(f, depsCopy, st.copyR, "复制 Markdown", style)
	dialogButton(f, depsClose, st.closeR, "关闭", widget.Primary)
	x, right := b.Left+px(20), b.Right-px(20)
	f.Text(dialogBox(x, b.Top+px(6), right-x, px(26)), gfx.FontSub, c.Muted, status, gfx.AlignLeft)
	if state.Loading {
		st.scroll, st.maxScroll = 0, 0
		return
	}

	view := gfx.Rect{Left: x, Top: b.Top + px(36), Right: right, Bottom: b.Bottom - px(56)}
	lineH := px(30)
	total := 2 + max(1, len(state.ReferencedBy)) + max(1, len(state.DependsOn))
	if state.Message != "" {
		total++
	}
	st.layout(f, view, total, lineH)
	// Scope row identities to the async load, including when refreshed in place.
	f.PushID(state.epoch)
	defer f.PopID()
	at := func(i int) gfx.Rect {
		return dialogBox(x, view.Top+int32(i-st.scroll)*lineH, right-x-px(14), lineH-px(2))
	}
	first, end := st.scroll, st.scroll+st.visible
	row := 0
	label := func(text string, role gfx.FontRole) {
		if row >= first && row < end {
			f.Text(at(row), role, c.Muted, text, gfx.AlignLeft)
		}
		row++
	}
	section := func(title, empty string, rows []dependencyRow, side int) {
		label(title, gfx.FontBodyBold)
		if len(rows) == 0 {
			label(empty, gfx.FontSub)
			return
		}
		for i := max(0, first-row); i < min(len(rows), end-row); i++ {
			item, r := rows[i], at(row+i)
			cmd := depsRowBase + host.CommandID(2*i+side)
			hit := f.Hit(f.ID(uint64(cmd)), cmd, r)
			bg := c.Panel
			if hit.Pressed {
				bg = c.Pressed
			} else if hit.Hovered || hit.Focused {
				bg = c.Hover
			}
			f.Fill(r, bg)
			name, typ := r, r
			name.Left += px(8)
			name.Right -= px(98)
			typ.Left, typ.Right = name.Right+px(4), r.Right-px(8)
			f.Text(name, gfx.FontBody, c.Text, item.Name, gfx.AlignLeft)
			f.Text(typ, gfx.FontSub, c.Muted, item.Type, gfx.AlignRight)
		}
		row += len(rows)
	}
	section("被谁引用（Referenced By）", "没有可见的引用对象", state.ReferencedBy, 0)
	section("依赖了谁（Depends On）", "没有可见的依赖对象", state.DependsOn, 1)
	if state.Message != "" {
		label(state.Message, gfx.FontSub)
	}
}

func (st *depsModalState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d := st.d
	if d.modal.depsModal != st {
		return
	}
	switch {
	case cmd == depsClose:
		w.Close()
	case d.deps.Loading || st.epoch != d.deps.epoch:
		return
	case cmd == depsCopy:
		d.copyWithToast(d.depsMarkdown(), "已复制依赖清单 Markdown")
	case cmd == depsRefresh:
		d.depsModalRefresh()
	case cmd >= depsRowBase:
		idx := int((cmd - depsRowBase) / 2)
		side, rows := "in", d.deps.ReferencedBy
		if (cmd-depsRowBase)%2 != 0 {
			side, rows = "out", d.deps.DependsOn
		}
		if idx >= len(rows) {
			return
		}
		name, fk := rows[idx].Name, d.deps.ForeignKeys
		d.closeModal()
		if fk {
			d.openForeignKeyRelation(side, idx)
		} else if name != "" {
			d.openDependencyTarget(name)
		}
	}
}
