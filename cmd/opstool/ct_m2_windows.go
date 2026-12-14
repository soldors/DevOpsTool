package main

// ct_m2_windows.go · 新建表设计器 M2：索引 / 外键 / 触发器页签、列选择器与便捷录入。
//
// 页内所有选择（索引列、外键本地列/引用表/引用列、预设、复制字段）共用一个
// 复选/单选面板（ctPicker），避免再引入独立窗口，也便于键盘与 DPI 一致。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

// ctPicker 是页内单选/多选面板。
type ctPicker struct {
	open    bool
	kind    string
	title   string
	items   []string
	multi   bool
	checked []bool
	order   []int
	hover   int
	rect    wapi.RECT
	confirm wapi.RECT
	target  int // 索引/外键/触发器的下标
}

// ctPickerRows 返回面板行矩形。
func (d *nativeWindow) ctPickerRows() []wapi.RECT {
	p := d.ctPicker
	if !p.open || len(p.items) == 0 {
		return nil
	}
	rowH := d.px(26)
	out := make([]wapi.RECT, 0, len(p.items))
	y := p.rect.Top + d.px(34)
	for range p.items {
		if y+rowH > p.rect.Bottom-d.px(8) {
			break
		}
		out = append(out, box(p.rect.Left+d.px(8), y, p.rect.Right-p.rect.Left-d.px(16), rowH))
		y += rowH
	}
	return out
}

// ctOpenPicker 打开页内选择面板。
func (d *nativeWindow) ctOpenPicker(kind, title string, items []string, multi bool, target int, preselected []string) {
	menuW := d.px(320)
	menuH := int32(len(items))*d.px(26) + d.px(46)
	maxH := d.px(320)
	if menuH > maxH {
		menuH = maxH
	}
	anchor := d.ctPage.grid
	rect := box(anchor.Left+d.px(60), anchor.Top+d.px(40), menuW, menuH)
	if rect.Bottom > d.ctPage.content.Bottom {
		rect.Top = max32(d.ctPage.content.Top+d.px(40), d.ctPage.content.Bottom-rect.Bottom+rect.Top)
	}
	p := ctPicker{open: true, kind: kind, title: title, items: items, multi: multi,
		checked: make([]bool, len(items)), rect: rect, target: target}
	for _, want := range preselected {
		for i, item := range items {
			if strings.EqualFold(item, want) {
				p.checked[i] = true
				p.order = append(p.order, i)
				break
			}
		}
	}
	d.ctPicker = p
	d.invalidate()
}

// ctPickerChosen 返回面板已选值（多选按点击顺序、单选取唯一选中）。
func (p *ctPicker) chosen() []string {
	out := make([]string, 0, len(p.items))
	for _, i := range p.order {
		if i >= 0 && i < len(p.items) && p.checked[i] {
			out = append(out, p.items[i])
		}
	}
	if !p.multi {
		for i, on := range p.checked {
			if on && i < len(p.items) {
				return []string{p.items[i]}
			}
		}
	}
	return out
}

// ctPaintPicker 绘制选择面板（覆盖在表格之上）。
func (d *nativeWindow) ctPaintPicker(dc uintptr, s *session, pal wsPalette) {
	pal2 := pal
	p, px := d.painter, d.px
	pk := d.ctPicker
	if !pk.open {
		return
	}
	aaFillRoundRect(dc, p, box(pk.rect.Left+px(2), pk.rect.Top+px(3), pk.rect.Right-pk.rect.Left, pk.rect.Bottom-pk.rect.Top),
		px(8), blendColor(pal2.Surface, pal2.Text, 0.12))
	aaFillRoundRect(dc, p, pk.rect, px(8), pal2.Surface)
	aaStrokeRoundRect(dc, p, pk.rect, px(8), pal2.Border, 1)
	p.textLeft(dc, box(pk.rect.Left+px(12), pk.rect.Top+px(8), pk.rect.Right-pk.rect.Left-px(24), px(20)),
		p.bodyStrong, pal2.Text, pk.title)
	rows := d.ctPickerRows()
	for i, r := range rows {
		if i >= len(pk.items) {
			break
		}
		if d.hoverIn(r) {
			aaFillRoundRect(dc, p, r, px(5), pal2.Surface3)
		}
		box2 := box(r.Left+px(4), r.Top+(r.Bottom-r.Top-px(16))/2, px(16), px(16))
		if pk.checked[i] {
			aaFillRoundRect(dc, p, box2, px(4), pal2.Accent)
			p.textCenter(dc, box2, p.status, pal2.AccentOnFill, "✓")
		} else {
			aaStrokeRoundRect(dc, p, box2, px(4), pal2.BorderStrong, 1)
		}
		p.textLeft(dc, box(box2.Right+px(8), r.Top, r.Right-box2.Right-px(12), r.Bottom-r.Top),
			p.body, pal2.Text, pk.items[i])
		d.hits.addFocus(r, act("ct-pick-item", fmt.Sprintf("%d", i), s.id), pk.items[i])
	}
	// 确定/取消（多选需要确认；单选点选即生效）
	if pk.multi {
		btn := box(pk.rect.Right-px(96), pk.rect.Bottom-px(34), px(84), px(26))
		aaFillRoundRect(dc, p, btn, px(5), pal2.Accent)
		p.textCenter(dc, btn, p.status, pal2.AccentOnFill, "确定")
		d.hits.addFocus(btn, act("ct-pick-confirm", "", s.id), "确定")
	}
	closeR := box(pk.rect.Right-px(28), pk.rect.Top+px(6), px(20), px(20))
	p.textCenter(dc, closeR, p.status, pal2.Text3, "✕")
	d.hits.addFocus(closeR, act("ct-pick-cancel", "", s.id), "取消选择")
}

// ctPickerItemAt 返回点击位置对应的面板行。
func (d *nativeWindow) ctPickerItemAt(x, y int32) int {
	for i, r := range d.ctPickerRows() {
		if insideRect(r, x, y) {
			return i
		}
	}
	return -1
}

// ---- 追加/删除与选择落库 ----

// ctHandlePickerAction 处理面板动作（返回 true 表示已消费）。
func (d *nativeWindow) ctHandlePickerAction(s *session, kind, value string) bool {
	if !d.ctPicker.open {
		return false
	}
	pk := &d.ctPicker
	switch kind {
	case "ct-pick-cancel":
		d.ctPicker = ctPicker{}
		d.invalidate()
		return true
	case "ct-pick-item":
		idx := -1
		if _, err := fmt.Sscanf(value, "%d", &idx); err == nil && idx >= 0 && idx < len(pk.items) {
			if pk.multi {
				pk.checked[idx] = !pk.checked[idx]
				if pk.checked[idx] {
					pk.order = append(pk.order, idx)
				} else {
					filtered := pk.order[:0]
					for _, v := range pk.order {
						if v != idx {
							filtered = append(filtered, v)
						}
					}
					pk.order = filtered
				}
			} else {
				for i := range pk.checked {
					pk.checked[i] = false
				}
				pk.checked[idx] = true
				pk.order = []int{idx}
				d.ctApplyPicker(s)
			}
			d.invalidate()
			return true
		}
		return true
	case "ct-pick-confirm":
		d.ctApplyPicker(s)
		return true
	}
	return false
}

// ctApplyPicker 把选择结果写入草稿。
func (d *nativeWindow) ctApplyPicker(s *session) {
	pk := d.ctPicker
	if s == nil || s.ct == nil {
		d.ctPicker = ctPicker{}
		return
	}
	draft := s.ct
	chosen := pk.chosen()
	switch pk.kind {
	case "idx-cols":
		draft.ctSetIndexColumns(pk.target, chosen)
	case "fk-local":
		draft.ctSetFKLocalColumns(pk.target, chosen)
	case "fk-ref":
		draft.ctSetFKRefColumns(pk.target, chosen)
	case "fk-table":
		if len(chosen) > 0 {
			parts := strings.SplitN(chosen[0], ".", 2)
			if len(parts) == 2 {
				draft.FKs[pk.target].RefSchema, draft.FKs[pk.target].RefTable = parts[0], parts[1]
			} else {
				draft.FKs[pk.target].RefTable = chosen[0]
			}
			// 换引用表后，之前的引用列不再可信。
			draft.FKs[pk.target].RefColumns = nil
		}
	case "preset":
		if len(chosen) > 0 {
			for _, preset := range ctPresetsFor(draft.Target.Dialect) {
				if preset.Name == chosen[0] {
					idx := draft.ctInsertPreset(preset)
					if len(idx) > 0 {
						draft.Selected = idx[0]
					}
					break
				}
			}
		}
	case "trigger-events":
		if pk.target >= 0 && pk.target < len(draft.Triggers) {
			draft.Triggers[pk.target].Events = chosen
		}
	case "copy-table":
		d.ctPicker = ctPicker{}
		if len(chosen) > 0 {
			d.ctCopySourceTable = chosen[0]
			cols := d.ctCachedTableColumns(chosen[0])
			if len(cols) == 0 {
				d.setToast("该表尚未加载字段：请先在对象浏览器展开它")
				return
			}
			d.ctOpenPicker("copy-cols", "选择要复制的字段："+chosen[0], ctColumnFieldNames(cols), true, -1, nil)
			// 已切换到下一个面板：不能落到函数末尾把新面板清空。
			return
		}
		return
	case "copy-cols":
		if len(chosen) > 0 {
			table := d.ctCopySourceTable
			defs := d.ctCachedTableFields(table, chosen)
			idx := draft.ctCopyFieldDefs(defs)
			if len(idx) > 0 {
				draft.Selected = idx[0]
			}
			d.setToast(fmt.Sprintf("已复制 %d 个字段定义", len(idx)))
		}
	}
	d.ctPicker = ctPicker{}
	d.ctMarkDirty(s)
}

// ctCachedTableColumns 从已加载的对象树节点取表的列名（按 "schema.table" 定位）。
func (d *nativeWindow) ctCachedTableColumns(ref string) []string {
	node := d.ctFindTableNode(ref)
	if node == nil {
		return nil
	}
	out := make([]string, 0, len(node.children))
	s := d.ctSession()
	if s == nil {
		return nil
	}
	for _, key := range node.children {
		if child := s.explorer.nodes[key]; child != nil && child.entry.Name != "" {
			out = append(out, child.entry.Name)
		}
	}
	return out
}

// ctColumnFieldNames 转成展示名。
func ctColumnFieldNames(cols []string) []string { return cols }

// ctCachedTableFields 依据列名取字段定义（类型/可空/注释来自目录）。
func (d *nativeWindow) ctCachedTableFields(ref string, cols []string) []ctField {
	node := d.ctFindTableNode(ref)
	s := d.ctSession()
	out := make([]ctField, 0, len(cols))
	if node == nil || s == nil {
		return out
	}
	want := map[string]bool{}
	for _, c := range cols {
		want[strings.ToLower(c)] = true
	}
	for _, key := range node.children {
		child := s.explorer.nodes[key]
		if child == nil || child.entry.Name == "" || !want[strings.ToLower(child.entry.Name)] {
			continue
		}
		f := ctParseColumnDetail(child.entry.Detail)
		f.Name = child.entry.Name
		f.Comment = child.entry.Comment
		if f.Type == "" {
			f.Type = ctDefaultField(ctDialectKey(nodeDialectOf(d, child)), 1).Type
		}
		out = append(out, f)
	}
	return out
}

// nodeDialectOf 返回节点所属连接的方言。
func nodeDialectOf(d *nativeWindow, n *explorerNode) string {
	if d == nil || n == nil {
		return ""
	}
	return d.nodeDialect(n)
}

// ctFindTableNode 在对象树里按 "schema.table" 或表名查找已加载的表节点。
func (d *nativeWindow) ctFindTableNode(ref string) *explorerNode {
	s := d.ctSession()
	if s == nil {
		return nil
	}
	// ref 可能是 "schema.table" 或裸表名。
	schema, table := "", ref
	if i := strings.LastIndex(ref, "."); i >= 0 {
		schema, table = ref[:i], ref[i+1:]
	}
	for _, n := range s.explorer.nodes {
		if n == nil || n.entry.Kind != browse.ExplorerTable {
			continue
		}
		if !strings.EqualFold(n.entry.Name, table) {
			continue
		}
		if schema != "" && !strings.EqualFold(n.entry.Schema, schema) {
			continue
		}
		return n
	}
	return nil
}

// ctTableRefs 返回已加载表的下拉项（"schema.table"）。
func (d *nativeWindow) ctTableRefs() []string {
	s := d.ctSession()
	if s == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range s.explorer.nodes {
		if n == nil || n.entry.Kind != browse.ExplorerTable || n.entry.Name == "" {
			continue
		}
		ref := n.entry.Name
		if n.entry.Schema != "" {
			ref = n.entry.Schema + "." + n.entry.Name
		}
		if !seen[strings.ToLower(ref)] {
			seen[strings.ToLower(ref)] = true
			out = append(out, ref)
		}
	}
	return out
}

// ctPickerForTab 为当前页签的"添加"动作或某行属性打开面板。
func (d *nativeWindow) ctPickerForTab(s *session, kind, value string) {
	draft := s.ct
	if draft == nil {
		return
	}
	switch kind {
	case "ct-add-index":
		idx := draft.ctAddIndex()
		draft.ActiveTab = ctTabIndexes
		d.ctMarkDirty(s)
		_ = idx
	case "ct-add-fk":
		idx := draft.ctAddForeignKey()
		draft.ActiveTab = ctTabFKs
		d.ctMarkDirty(s)
		_ = idx
	case "ct-add-trigger":
		draft.ctAddTrigger()
		draft.ActiveTab = ctTabTriggers
		d.ctMarkDirty(s)
	case "ct-idx-cols":
		idx, _ := atoiCT(value)
		d.ctOpenPicker("idx-cols", "选择索引列（按点击顺序）：", draft.ctColumnNames(), true, idx, draft.Indexes[idx].Columns)
	case "ct-fk-local":
		idx, _ := atoiCT(value)
		d.ctOpenPicker("fk-local", "选择本地列（与引用列一一对应）：", draft.ctColumnNames(), true, idx, draft.FKs[idx].Columns)
	case "ct-fk-table":
		idx, _ := atoiCT(value)
		refs := d.ctTableRefs()
		if len(refs) == 0 {
			d.setToast("尚未加载其它表：请先在对象浏览器展开「表」分类")
			return
		}
		d.ctOpenPicker("fk-table", "选择引用表：", refs, false, idx, nil)
	case "ct-fk-ref":
		idx, _ := atoiCT(value)
		fk := draft.FKs[idx]
		ref := fk.RefTable
		if fk.RefSchema != "" {
			ref = fk.RefSchema + "." + fk.RefTable
		}
		cols := d.ctCachedTableColumns(ref)
		if len(cols) == 0 {
			d.setToast("引用表字段尚未加载：请先在对象浏览器展开该表")
			return
		}
		d.ctOpenPicker("fk-ref", "选择引用列（顺序与本地列一致）：", cols, true, idx, fk.RefColumns)
	case "ct-preset-fields":
		items := make([]string, 0, 4)
		for _, p := range ctPresetsFor(draft.Target.Dialect) {
			items = append(items, p.Name)
		}
		d.ctOpenPicker("preset", "插入预设字段：", items, false, -1, nil)
	case "ct-copy-fields":
		refs := d.ctTableRefs()
		if len(refs) == 0 {
			d.setToast("尚未加载其它表：请先在对象浏览器展开「表」分类")
			return
		}
		d.ctOpenPicker("copy-table", "从哪个表复制字段：", refs, false, -1, nil)
	case "ct-fk-ondelete":
		idx, _ := atoiCT(value)
		draft.FKs[idx].OnDelete = ctCycleAction(draft.FKs[idx].OnDelete)
		d.ctMarkDirty(s)
	case "ct-fk-onupdate":
		idx, _ := atoiCT(value)
		draft.FKs[idx].OnUpdate = ctCycleAction(draft.FKs[idx].OnUpdate)
		d.ctMarkDirty(s)
	case "ct-idx-unique":
		idx, _ := atoiCT(value)
		draft.Indexes[idx].Unique = !draft.Indexes[idx].Unique
		d.ctMarkDirty(s)
	case "ct-trigger-timing":
		idx, _ := atoiCT(value)
		draft.Triggers[idx].Timing = ctCycleTiming(draft.Triggers[idx].Timing)
		d.ctMarkDirty(s)
	case "ct-trigger-events":
		idx, _ := atoiCT(value)
		d.ctOpenPicker("trigger-events", "触发器事件：", ctTriggerEvents, true, idx, draft.Triggers[idx].Events)
	case "ct-del-index":
		if idx, err := atoiCT(value); err == nil && idx >= 0 && idx < len(draft.Indexes) {
			draft.Indexes = append(draft.Indexes[:idx], draft.Indexes[idx+1:]...)
			d.ctMarkDirty(s)
		}
	case "ct-del-fk":
		if idx, err := atoiCT(value); err == nil && idx >= 0 && idx < len(draft.FKs) {
			draft.FKs = append(draft.FKs[:idx], draft.FKs[idx+1:]...)
			d.ctMarkDirty(s)
		}
	case "ct-del-trigger":
		if idx, err := atoiCT(value); err == nil && idx >= 0 && idx < len(draft.Triggers) {
			draft.Triggers = append(draft.Triggers[:idx], draft.Triggers[idx+1:]...)
			d.ctMarkDirty(s)
		}
	}
}

// ctParseColumnDetail 把目录里的列类型描述（如 "nvarchar(200)"、"int4"）解析成字段定义。
// 目录不提供可空性时默认允许 NULL，用户可在页面上调整。
func ctParseColumnDetail(detail string) ctField {
	f := ctField{Nullable: true}
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return f
	}
	if i := strings.Index(detail, "("); i > 0 && strings.HasSuffix(detail, ")") {
		f.Type = strings.TrimSpace(detail[:i])
		args := strings.TrimSuffix(detail[i+1:], ")")
		parts := strings.SplitN(args, ",", 2)
		f.Length = strings.TrimSpace(parts[0])
		if len(parts) == 2 {
			f.Scale = strings.TrimSpace(parts[1])
		}
		return f
	}
	f.Type = detail
	return f
}
