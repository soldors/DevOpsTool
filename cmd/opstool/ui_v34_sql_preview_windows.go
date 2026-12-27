package main

// ui_v34_sql_preview_windows.go · v34 D34-01 对象详情、列元数据与只读预览
//
// 交付：对象详情的限定名、列概览（序号/名称/类型/可空/生成列）与只读预览入口
// （查看、复制、插入当前标签、插入新标签）。
//
// 约束：
//   - 预览文本只依据**已有目录快照**生成，不发起任何数据库执行；
//   - 执行仍走现有显式运行操作（F5 / 执行按钮）；
//   - 列元数据来源：live 目录的 s.catalog.columns（Core C34-01 接通前的现有入口）
//     或演示目录 objectColumns()；两者都没有时给出"能力不可用"回退文案。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// v34ColumnMeta 是详情列概览的一行。
type v34ColumnMeta struct {
	Index    int
	Name     string
	Type     string
	Nullable bool
	Default  string
}

// v34ObjectMeta 是对象详情的展示模型。
type v34ObjectMeta struct {
	Object     string
	AssetName  string
	Database   string
	Schema     string
	Qualified  string
	ReadOnly   bool
	Columns    []v34ColumnMeta
	Capability string // "" 表示可用；否则为不可用原因
}

// v34QuoteIdent 在标识符需要时加双引号（保留大小写/特殊字符）。
func v34QuoteIdent(name string) string {
	if name == "" {
		return ""
	}
	simple := true
	for i, r := range name {
		ok := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if i > 0 {
			ok = ok || (r >= '0' && r <= '9')
		}
		if !ok {
			simple = false
			break
		}
	}
	if simple && !strings.EqualFold(name, strings.ToUpper(name)) {
		// PostgreSQL 折叠为小写：需要保形时才加引号。
		simple = false
	}
	if simple {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// v34ObjectMetaFor 汇总当前会话对象的限定名与列概览。
func v34ObjectMetaFor(d *nativeWindow) v34ObjectMeta {
	var meta v34ObjectMeta
	s := d.app.currentSession()
	if s == nil || s.object == "" || s.objectAsset == "" {
		return meta
	}
	meta.Object = s.object
	if a := d.app.assetFor(s.objectAsset); a != nil {
		meta.AssetName = a.name
		meta.Database = a.db
		meta.ReadOnly = a.readOnly
	}
	if s.catalog.req.Database != "" {
		meta.Database = s.catalog.req.Database
	}
	meta.Schema = s.catalog.req.Schema

	// 对象名可能已带 schema（如 sales.orders）：按点分段限定，避免把整串当标识符。
	name := meta.Object
	if dot := strings.Index(meta.Object, "."); s.catalog.req.Relation == "" && dot > 0 && dot < len(meta.Object)-1 {
		if meta.Schema == "" {
			meta.Schema = meta.Object[:dot]
		}
		name = meta.Object[dot+1:]
	}
	parts := make([]string, 0, 3)
	for _, p := range []string{meta.Database, meta.Schema, name} {
		if p != "" {
			parts = append(parts, v34QuoteIdent(p))
		}
	}
	meta.Qualified = strings.Join(parts, ".")
	driver := d.explorerDriver(s.objectAsset)
	if driver == core.DriverMSSQL {
		meta.Qualified = mssqlQualified(meta.Database, meta.Schema, name)
	} else if driver == core.DriverMySQL || driver == core.DriverOracle {
		meta.Qualified = sqlident.QuoteQualified(string(driver), firstNonEmpty(meta.Schema, meta.Database), name)
	} else if s.explorer.inspected != "" && meta.Database != "" && meta.Schema != "" {
		meta.Qualified = postgres.QuoteQualified(meta.Database, meta.Schema, name)
	}

	for i, col := range s.catalog.columns {
		idx := col.Position
		if idx <= 0 {
			idx = i + 1
		}
		meta.Columns = append(meta.Columns, v34ColumnMeta{
			Index: idx, Name: col.Name, Type: col.TypeName,
			Nullable: col.Nullable, Default: col.Default,
		})
	}
	if len(meta.Columns) == 0 && d.live == nil {
		// 演示目录：只有名称/标签，类型与可空性未知。
		if cols := objectColumns(s.object); len(cols) > 0 {
			for i, col := range cols {
				meta.Columns = append(meta.Columns, v34ColumnMeta{Index: i + 1, Name: col.key, Type: col.label})
			}
			meta.Capability = "列类型元数据待 Core 契约（C34-01）"
		}
	}
	if len(meta.Columns) == 0 {
		if s.catalog.columnMessage != "" {
			meta.Capability = s.catalog.columnMessage
		} else {
			meta.Capability = "列元数据不可用：请展开对象或等待 Core 契约（C34-01）"
		}
	}
	return meta
}

// v34PreviewLimit 是只读预览的默认行数上限（与现有结果预览上限一致的口径）。
const v34PreviewLimit = 100

// v34PreviewSQL 依据列概览生成只读预览语句；不执行、不改目标。
func v34PreviewSQL(meta v34ObjectMeta) string {
	if meta.Qualified == "" {
		return ""
	}
	cols := "*"
	if len(meta.Columns) > 0 {
		names := make([]string, 0, len(meta.Columns))
		for _, c := range meta.Columns {
			names = append(names, v34QuoteIdent(c.Name))
		}
		cols = strings.Join(names, ", ")
	}
	var b strings.Builder
	b.WriteString("SELECT ")
	b.WriteString(cols)
	b.WriteString("\nFROM ")
	b.WriteString(meta.Qualified)
	b.WriteString("\nLIMIT 100;")
	return b.String()
}

func (d *nativeWindow) v34PreviewSQLFor(meta v34ObjectMeta) string {
	if d.live == nil {
		return v34PreviewSQL(meta)
	}
	s := d.app.currentSession()
	if s == nil || s.object == "" || s.objectAsset == "" {
		return ""
	}
	if d.live.assets == nil {
		return v34PreviewSQL(meta)
	}
	record, ok := d.live.assets.Get(core.AssetID(s.objectAsset))
	if !ok {
		return ""
	}
	if record.Driver == core.DriverMSSQL || record.Driver == core.DriverMySQL || record.Driver == core.DriverOracle {
		n := s.explorer.nodes[s.explorer.inspected]
		if n == nil || n.asset != s.objectAsset || !explorerIsRelation(n) {
			return ""
		}
		return d.explorerSQLTemplateFor(n.asset, n.entry, "open")
	}
	if record.Driver != core.DriverPostgres {
		return ""
	}
	database := s.catalog.req.Database
	if database == "" {
		database = record.Database
	}
	schema, relation := s.catalog.req.Schema, s.catalog.req.Relation
	if schema == "" || relation == "" {
		return ""
	}
	if s.catalog.columnTotal > int64(len(s.catalog.columnDetails)) {
		return ""
	}
	kind := s.objectKind
	if kind == "" {
		kind = browse.ObjectTable
	}
	ref := browse.ObjectRef{
		AssetID: record.ID, Driver: record.Driver, Database: database,
		Schema: schema, Relation: relation, Kind: kind,
	}
	if n := s.explorer.nodes[s.explorer.inspected]; n != nil {
		ref.OID = n.entry.OID
	}
	preview, err := postgres.BuildPreview(ref, s.catalog.columnDetails, nil, v34PreviewLimit)
	if err != nil {
		return ""
	}
	return preview.SQL
}

// v34PreviewAction 装配预览控件动作（D3861–D3865 的"控件动作"）。
func v34PreviewAction(kind string) action {
	return act(kind, "", 0)
}

// v34PreviewKinds 是详情里注册的预览控件种类。
var v34PreviewKinds = [...]string{"insp-preview", "insp-preview-copy", "insp-preview-insert", "insp-preview-newtab"}

// v34InsertPreview 把预览语句插入当前标签（或新标签），返回目标会话与光标位置。
func (d *nativeWindow) v34InsertPreview(newTab bool) (int, int, bool) {
	meta := v34ObjectMetaFor(d)
	sqlText := d.v34PreviewSQLFor(meta)
	if strings.TrimSpace(sqlText) == "" {
		return 0, 0, false
	}
	s := d.app.currentSession()
	if s == nil {
		return 0, 0, false
	}
	if newTab {
		if n := s.explorer.nodes[s.explorer.inspected]; n != nil {
			d.newExplorerQuery(n.asset, n.entry.Database, n.entry.Name, sqlText)
			return d.app.currentSession().id, len(sqlText), true
		}
		if pane, ok := d.panes[s.id]; ok {
			s.text = pane.GetText()
			s.anchor, s.cursor = pane.SelectionEndpoints()
			s.scrollTop = pane.FirstVisibleLine()
			s.viewSaved = true
		}
		d.newSession()
		s = d.app.currentSession()
		if s == nil {
			return 0, 0, false
		}
	}
	pane := d.panes[s.id]
	if pane == nil {
		s.text += sqlText
		return s.id, len(s.text), true
	}
	text := pane.GetText()
	_, caret := pane.SelectionEndpoints()
	if caret < 0 || caret > len(text) {
		caret = len(text)
	}
	merged := text[:caret] + sqlText + text[caret:]
	pane.SetText(merged)
	pane.SetCaret(caret + len(sqlText))
	return s.id, caret + len(sqlText), true
}

// v34CopyPreview 把预览语句写入剪贴板。
func (d *nativeWindow) v34CopyPreview() bool {
	sqlText := d.v34PreviewSQLFor(v34ObjectMetaFor(d))
	if strings.TrimSpace(sqlText) == "" {
		return false
	}
	d.copyClipboardNotice(sqlText, "已复制只读预览 SQL")
	return true
}

// v34PreviewPanel 绘制"只读预览"区块并注册控件命中。
func (d *nativeWindow) v34PreviewPanel(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, y int32, meta v34ObjectMeta) int32 {
	px := d.px
	x := r.Left + px(16)
	innerW := r.Right - r.Left - px(32)
	p.textLeft(dc, box(x, y, innerW, px(20)), p.tableHead, c.Muted, "只读预览")
	y += px(24)
	sqlText := d.v34PreviewSQLFor(meta)
	if sqlText == "" {
		p.textLeft(dc, box(x, y, innerW, px(22)), p.table, c.Muted, "选择对象后可生成预览语句")
		return y + px(24)
	}
	// 语句（最多 4 行，超出省略）
	lines := strings.Split(sqlText, "\n")
	if len(lines) > 4 {
		lines = append(lines[:4], "…")
	}
	blockH := int32(len(lines))*px(18) + px(12)
	block := box(x, y, innerW, blockH)
	p.roundRect(dc, block, px(radiusControl), c.Raised)
	p.roundFrame(dc, block, px(radiusControl), c.Border, 1)
	for i, line := range lines {
		p.textLeft(dc, box(block.Left+px(8), block.Top+px(6)+int32(i)*px(18), block.Right-block.Left-px(16), px(18)), p.table, c.Text, line)
	}
	y += blockH + px(8)

	// 控件：查看 / 复制 / 插入当前标签 / 插入新标签
	btnH := px(28)
	gap := px(6)
	// 详情宽度约 320 逻辑像素：固定两行两列，避免换行时机随主题/宽度抖动。
	half := (innerW - gap) / 2
	labels := []string{"查看预览", "复制 SQL", "插入当前标签", "插入新标签"}
	for i, kind := range v34PreviewKinds {
		col := i % 2
		if i == 0 || i == 2 {
			y += gap
		}
		btn := box(x+int32(col)*(half+gap), y, half, btnH)
		drawSecondaryButton(dc, p, c, btn, labels[i], true, d.hoverIn(btn))
		d.hits.addFocus(btn, v34PreviewAction(kind), labels[i])
	}
	return y + btnH + px(10)
}
