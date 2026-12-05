package main

// edit_table_windows.go · 「编辑数据」标签页（第 1 批）：
// 绑定上下文、初始查询、可折叠 SQL 窗格、顶部操作条与单表可编辑判定器。
//
// 本批不实现网格提交/INS·DEL 与键盘扩展：仅骨架、布局、只读降级判定与执行链路复用。

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// editTableBinding 是编辑标签页不可变的表上下文。
type editTableBinding struct {
	ConnID         string
	ConnName       string
	Database       string
	Schema         string
	Table          string
	Dialect        string
	PKColumns      []string
	UniqueColumns  []string
	UseOracleRowID bool
	ReadOnlyReason string
	SQLCollapsed   bool
}

// editTableState 是编辑页的运行时状态。
type editTableState struct {
	binding editTableBinding
	loading bool
	loaded  bool
	// readOnly 与 reason 由判定器在每次查询后写入（含强制锁定只读）。
	readOnly bool
	reason   string
	notice   string
	// rowLimit 是本标签的行数上限（0 表示不限；默认沿用设置值）。
	rowLimit int
	started  bool
	// staged 是本地脏数据（改格/新增/删行/冲突预留）。
	staged editStagedState
	// selectedRow 是当前选中行（原始行索引；>= baseRows 表示新增行）。
	selectedRow int
	// displayOrigRow 是展示行 -> 原始行（-1 表示未提交新增行）。
	displayOrigRow []int
}

// activeEditTable 返回当前活动标签的编辑页状态。
func (d *nativeWindow) activeEditTable() *editTableState {
	s := d.app.currentSession()
	if s == nil {
		return nil
	}
	return s.editTable
}

// editTableRowLimit 返回本标签生效的行数上限（0 = 不限）。
func (d *nativeWindow) editTableRowLimit(s *session) int {
	if s != nil && s.editTable != nil && s.editTable.started {
		if s.editTable.rowLimit > 0 || s.editTable.rowLimit == -1 {
			if s.editTable.rowLimit > 0 {
				return s.editTable.rowLimit
			}
			return 0
		}
	}
	return d.app.settings.MaxRows
}

// ---- 单表可编辑判定器（纯函数） ----

// editSelectVerdict 是判定结果。
type editSelectVerdict struct {
	OK     bool
	Reason string
	Target string
}

// editKeywordSet 是需要拒绝的结构关键字（不含 JOIN 的字符串/注释内出现）。
var editForbiddenKeywords = []struct{ kw, reason string }{
	{"JOIN", "结果包含 JOIN，已切换只读"},
	{"UNION", "结果包含 UNION，已切换只读"},
	{"INTERSECT", "结果包含 INTERSECT，已切换只读"},
	{"EXCEPT", "结果包含 EXCEPT，已切换只读"},
	{"GROUP", "结果包含 GROUP BY，已切换只读"},
	{"HAVING", "结果包含 HAVING，已切换只读"},
	{"DISTINCT", "结果包含 DISTINCT，已切换只读"},
}

// editSQLTokens 去掉注释与字符串字面量，返回大写词元序列（标识符保留原文以便比对表名）。
//
// 解析目的仅为判定，不做完整 SQL 语法分析：
//   - 单引号字符串、双引号/方括号/反引号标识符内的内容整体保留（标识符去引号）；
//   - `--` 行注释、`/* */` 块注释直接跳过。
func editSQLTokens(sqlText string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(sqlText); i++ {
		c := sqlText[i]
		switch {
		case c == '-' && i+1 < len(sqlText) && sqlText[i+1] == '-':
			flush()
			for i < len(sqlText) && sqlText[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(sqlText) && sqlText[i+1] == '*':
			flush()
			i += 2
			for i+1 < len(sqlText) && !(sqlText[i] == '*' && sqlText[i+1] == '/') {
				i++
			}
			i++
		case c == '\'':
			flush()
			i++
			var lit strings.Builder
			for i < len(sqlText) {
				if sqlText[i] == '\'' {
					if i+1 < len(sqlText) && sqlText[i+1] == '\'' {
						lit.WriteByte('\'')
						i += 2
						continue
					}
					break
				}
				lit.WriteByte(sqlText[i])
				i++
			}
			out = append(out, "'"+lit.String()+"'")
		case c == '"' || c == '`' || c == '[':
			// 引号标识符并入当前 token，保留 schema.table 的完整性。
			closer := c
			if c == '[' {
				closer = ']'
			}
			i++
			var id strings.Builder
			for i < len(sqlText) && sqlText[i] != closer {
				if sqlText[i] == closer && i+1 < len(sqlText) && sqlText[i+1] == closer {
					id.WriteByte(closer)
					i += 2
					continue
				}
				id.WriteByte(sqlText[i])
				i++
			}
			cur.WriteString(id.String())
		case c == ';':
			flush()
			out = append(out, ";")
		case c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ',':
			flush()
		case c == '(' || c == ')':
			flush()
			out = append(out, string(c))
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return out
}

// editTableValidateSelect 判定一条 SQL 是否仍是"可直改的单表查询"。
//
// forcedLocked 为 true（连接强制锁定只读）时无论 SQL 如何都降级只读。
func editTableValidateSelect(sqlText, dialect, schema, table string, keys []string, useRowID, forcedLocked bool, resultColumns []string) editSelectVerdict {
	trimmed := strings.TrimSpace(sqlText)
	if trimmed == "" {
		return editSelectVerdict{Reason: "SQL 为空"}
	}
	if forcedLocked {
		return editSelectVerdict{Reason: "连接已强制锁定只读"}
	}
	tokens := editSQLTokens(trimmed)
	if len(tokens) == 0 {
		return editSelectVerdict{Reason: "SQL 为空"}
	}
	// 去掉尾部分号后，任何剩余分号都意味着多语句。
	for len(tokens) > 0 && tokens[len(tokens)-1] == ";" {
		tokens = tokens[:len(tokens)-1]
	}
	for _, tok := range tokens {
		if tok == ";" {
			return editSelectVerdict{Reason: "只允许单条 SELECT 查询"}
		}
	}
	if len(tokens) == 0 {
		return editSelectVerdict{Reason: "SQL 为空"}
	}
	if !strings.EqualFold(tokens[0], "SELECT") {
		return editSelectVerdict{Reason: "只允许单条 SELECT 查询"}
	}
	for _, tok := range tokens {
		upper := strings.ToUpper(strings.Trim(tok, "()"))
		for _, bad := range editForbiddenKeywords {
			if upper == bad.kw {
				return editSelectVerdict{Reason: bad.reason}
			}
		}
	}
	// 定位 FROM 后第一个标识符。
	fromIdx := -1
	for i, tok := range tokens {
		if strings.EqualFold(tok, "FROM") {
			fromIdx = i
			break
		}
	}
	if fromIdx < 0 || fromIdx+1 >= len(tokens) {
		return editSelectVerdict{Reason: "缺少 FROM 子句"}
	}
	if tokens[fromIdx+1] == "(" {
		return editSelectVerdict{Reason: "FROM 子查询不可直接编辑"}
	}
	ref := tokens[fromIdx+1]
	refSchema, refTable := "", ref
	if i := strings.LastIndex(ref, "."); i >= 0 {
		refSchema, refTable = ref[:i], ref[i+1:]
	}
	if !strings.EqualFold(strings.TrimSpace(refTable), strings.TrimSpace(table)) {
		return editSelectVerdict{Reason: "查询目标表 " + refTable + " 与绑定表 " + table + " 不一致，已切换只读",
			Target: ref}
	}
	if schema != "" && refSchema != "" && !strings.EqualFold(strings.TrimSpace(refSchema), strings.TrimSpace(schema)) {
		return editSelectVerdict{Reason: "查询 Schema " + refSchema + " 与绑定 " + schema + " 不一致，已切换只读"}
	}
	// 定位键完整性。
	if len(keys) == 0 && !useRowID {
		return editSelectVerdict{Reason: "无主键表不支持网格直改，请使用 SQL 更新"}
	}
	if len(resultColumns) > 0 {
		seen := make(map[string]bool, len(resultColumns))
		for _, c := range resultColumns {
			seen[strings.ToLower(c)] = true
		}
		for _, key := range keys {
			if !seen[strings.ToLower(key)] {
				return editSelectVerdict{Reason: "结果缺少主键列 `" + key + "`，已切换只读"}
			}
		}
		if useRowID && !seen["__opstool_rowid__"] && !seen["rowid"] {
			return editSelectVerdict{Reason: "结果缺少 ROWID 定位列，已切换只读"}
		}
	}
	_ = dialect
	return editSelectVerdict{OK: true, Target: ref}
}

// ---- 初始 SQL ----

// editTableInitialSQL 生成目标表的初始单表查询。
// 不硬编码 TOP/LIMIT（由行数上限控制）；Oracle 无主键时附带 ROWID 定位列。
func editTableInitialSQL(dialect, schema, table string, useRowID bool) string {
	qualified := sqlident.QuoteQualified(dialect, schema, table)
	if useRowID {
		return `SELECT t.ROWID AS "__OPSTOOL_ROWID__", t.* FROM ` + qualified + " t"
	}
	return "SELECT * FROM " + qualified
}

// ---- 打开编辑标签 ----

// editTableBadge 返回目标徽标文本。
func editTableBadge(b editTableBinding) string {
	parts := make([]string, 0, 3)
	if b.ConnID != "" {
		parts = append(parts, b.ConnName)
	}
	scope := b.Table
	if b.Schema != "" {
		scope = b.Schema + "." + b.Table
	}
	if b.Database != "" {
		scope = b.Database + "/" + scope
	}
	parts = append(parts, scope)
	return strings.Join(parts, " · ")
}

// editTableLocatorBadge 返回定位依据徽标。
func editTableLocatorBadge(b editTableBinding) string {
	if len(b.PKColumns) > 0 {
		return "主键: " + strings.Join(b.PKColumns, ", ")
	}
	if len(b.UniqueColumns) > 0 {
		return "唯一键: " + strings.Join(b.UniqueColumns, ", ")
	}
	if b.UseOracleRowID {
		return "Oracle ROWID"
	}
	return "只读"
}

// openEditDataTab 打开「编辑数据」标签（唯一入口：表节点右键）。
func (d *nativeWindow) openEditDataTab(node *explorerNode) {
	if node == nil || node.entry.Kind != browse.ExplorerTable {
		d.setToast("请选择表节点后再编辑数据")
		return
	}
	if d.live == nil || d.live.assets == nil {
		d.setToast("连接服务未就绪，稍后再试")
		return
	}
	assetID := firstNonEmpty(node.asset, "")
	record, ok := d.live.assets.Get(core.AssetID(assetID))
	if !ok {
		d.setToast("连接不存在或已删除")
		return
	}
	dialect := d.nodeDialect(node)
	if dialect == "" {
		dialect = editDialectOfDriver(string(record.Driver))
	}
	_ = dialect
	schema := node.entry.Schema
	table := node.entry.Name
	if table == "" {
		table = node.label
	}
	binding := editTableBinding{ConnID: assetID, ConnName: record.Name,
		Database: firstNonEmpty(node.entry.Database, record.Database),
		Schema:   schema, Table: table, Dialect: sqlident.Normalize(dialect)}
	// 强制锁定只读：仍可打开，但写死只读并标注原因。
	if d.app.settings.ReadOnlyPolicy == ReadOnlyForceLocked {
		binding.ReadOnlyReason = "连接已强制锁定只读"
	}
	sqlText := editTableInitialSQL(binding.Dialect, binding.Schema, binding.Table, false)
	tab := d.newExplorerQuerySchema(assetID, binding.Database, binding.Schema,
		"[编辑] "+table, sqlText)
	if tab == nil {
		return
	}
	tab.name = "[编辑] " + table
	tab.editTable = &editTableState{binding: binding, rowLimit: d.app.settings.MaxRows, started: true,
		selectedRow: -1, staged: newEditStagedState(0)}
	tab.savedHash = sessionTextHash(tab.text)
	d.loadEditTableMetadata(tab)
	d.runCurrent()
	d.invalidate()
}

// loadEditTableMetadata 异步加载主键/唯一键列；Oracle 无主键表启用 ROWID 并重写查询。
func (d *nativeWindow) loadEditTableMetadata(s *session) {
	if s == nil || s.editTable == nil || d.live == nil {
		return
	}
	state := s.editTable
	binding := state.binding
	live := d.live
	state.loading = true
	go func() {
		ctx, cancel := context.WithTimeout(live.ctx, 8*time.Second)
		defer cancel()
		target, ok := d.liveSQLTarget(s)
		var columns []browse.ColumnDetail
		var err error
		if ok {
			secrets, serr := live.creds.Resolve(ctx, target.CredentialRef)
			if serr == nil {
				columns, err = live.safeUpdateColumns(ctx, target, secrets, binding.Schema, binding.Table)
			} else {
				err = serr
			}
		} else {
			err = core.NewError(core.ErrState, "edit-table.meta", "连接目标不可用", nil)
		}
		d.postToUI(func() {
			if s.editTable != state {
				return
			}
			state.loading = false
			state.loaded = true
			if err != nil {
				state.reason = "无法读取表主键元数据，已切换只读"
				state.readOnly = true
				d.invalidate()
				return
			}
			pks := make([]string, 0, 2)
			for _, col := range columns {
				if col.PrimaryKey {
					pks = append(pks, col.Name)
				}
			}
			state.binding.PKColumns = pks
			if len(pks) == 0 && binding.Dialect == sqlident.Oracle {
				// Oracle 无主键：启用 ROWID 定位，并把查询改为带定位列的形态。
				state.binding.UseOracleRowID = true
				newSQL := editTableInitialSQL(binding.Dialect, binding.Schema, binding.Table, true)
				if pane, ok := d.panes[s.id]; ok && pane != nil {
					pane.SetText(newSQL)
				}
				s.text = newSQL
				s.savedHash = sessionTextHash(newSQL)
				d.runCurrent()
			}
			d.invalidate()
		})
	}()
}

// editTableAfterResult 在编辑标签每次查询完成后运行判定器，必要时降级只读。
func (d *nativeWindow) editTableAfterResult(s *session) {
	state := s.editTable
	if state == nil {
		return
	}
	dialect := state.binding.Dialect
	activeSQL := s.text
	if pane, ok := d.panes[s.id]; ok && pane != nil {
		activeSQL = pane.GetText()
	}
	var cols []string
	if s.result != nil {
		for _, col := range s.result.columns {
			cols = append(cols, col.label)
		}
	}
	forcedLocked := d.readOnlyPolicyForSession(s) == PolicyLockedReadOnly ||
		state.binding.ReadOnlyReason != ""
	verdict := editTableValidateSelect(activeSQL, dialect, state.binding.Schema,
		state.binding.Table, state.binding.PKColumns, state.binding.UseOracleRowID, forcedLocked, cols)
	d.editTableLoadBase(s)
	state.reason = verdict.Reason
	state.readOnly = !verdict.OK
	if !verdict.OK && verdict.Reason != "" {
		state.notice = verdict.Reason
	}
	d.invalidate()
}

// toggleEditTableSQL 折叠/展开 SQL 窗格。
func (d *nativeWindow) toggleEditTableSQL(s *session) {
	if s == nil || s.editTable == nil {
		return
	}
	s.editTable.binding.SQLCollapsed = !s.editTable.binding.SQLCollapsed
	d.relayout()
	d.invalidate()
}

// cycleEditTableRowLimit 在 200 / 1000 / 5000 / 不限 之间循环。
func (d *nativeWindow) cycleEditTableRowLimit(s *session) {
	if s == nil || s.editTable == nil {
		return
	}
	state := s.editTable
	switch state.rowLimit {
	case 200:
		state.rowLimit = 1000
	case 1000:
		state.rowLimit = 5000
	case 5000:
		state.rowLimit = -1 // 不限
	default:
		state.rowLimit = 200
	}
	d.setToast("行数上限：" + editTableRowLimitLabel(state.rowLimit))
	d.invalidate()
}

func editTableRowLimitLabel(limit int) string {
	if limit <= 0 {
		return "不限"
	}
	return itoaSmall(limit) + " 行"
}

// ---- 顶部操作条绘制 ----

// editTableBarRects 计算操作条内各命中矩形（单行、右侧动作组固定宽度）。
type editTableBarRects struct {
	badge, locator    wapi.RECT
	rows, run, toggle wapi.RECT
	actions           []wapi.RECT // 五组动作按钮
}

// editTableBarGeometry 纯函数：依据操作条矩形与 DPI 计算各控件位置。
func editTableBarGeometry(p func(int32) int32, bar wapi.RECT) editTableBarRects {
	var out editTableBarRects
	h := bar.Bottom - bar.Top
	pad := p(10)
	btnH := min(p(26), max(p(20), h-p(6)))
	y := bar.Top + (h-btnH)/2
	// 右侧动作组：五枚按钮固定宽度，从右往左排。
	labels := []int32{int32(p(58)), p(58), p(78), p(58), p(86)}
	x := bar.Right - pad
	rects := make([]wapi.RECT, len(labels))
	for i := len(labels) - 1; i >= 0; i-- {
		w := labels[i]
		rects[i] = box(x-w, y, w, btnH)
		x -= w + p(4)
	}
	out.actions = rects
	// 折叠/执行/行数：紧邻动作组左侧。
	toggleW := p(78)
	out.toggle = box(x-toggleW, y, toggleW, btnH)
	x -= toggleW + p(6)
	runW := p(64)
	out.run = box(x-runW, y, runW, btnH)
	x -= runW + p(6)
	rowsW := p(96)
	out.rows = box(x-rowsW, y, rowsW, btnH)
	x -= rowsW + p(8)
	// 左侧徽标区：目标徽标 + 定位依据徽标依次排列，互不重叠。
	left := bar.Left + pad
	availW := x - left
	if availW < p(160) {
		availW = p(160)
	}
	locW := min(p(190), max(p(80), availW/3))
	badgeW := max(p(80), availW-locW-p(6))
	out.badge = box(left, bar.Top, badgeW, h)
	out.locator = box(left+badgeW+p(6), bar.Top, locW, h)
	return out
}

// paintEditTableBar 绘制编辑页顶部操作条（替代 SQL 工具栏的位置）。
func (d *nativeWindow) paintEditTableBar(dc uintptr, l layout, s *session) {
	p, pal, px := d.painter, d.ws(), d.px
	bar := l.toolbar
	if s == nil || s.editTable == nil || bar.Right <= bar.Left {
		return
	}
	state := s.editTable
	p.fillRect(dc, bar, pal.Surface2)
	drawCrispHLine(p, dc, bar.Left, bar.Bottom-1, bar.Right-bar.Left, pal.Border)
	geo := editTableBarGeometry(px, bar)

	// 目标徽标（超长省略）。
	badgeText := editTableBadge(state.binding)
	p.textLeft(dc, box(geo.badge.Left, geo.badge.Top, geo.badge.Right-geo.badge.Left, geo.badge.Bottom-geo.badge.Top),
		p.table, pal.Text, ellipsize(dc, p.table, badgeText, geo.badge.Right-geo.badge.Left))
	// 定位依据徽标。
	loc := editTableLocatorBadge(state.binding)
	locFill, locInk := pal.Surface3, pal.Text2
	if state.readOnly {
		loc = "只读: " + firstNonEmpty(state.reason, "缺少主键列")
		locFill, locInk = blendColor(pal.Surface, 0xE0A000, 0.18), 0xB06A00
	} else if len(state.binding.PKColumns) > 0 || state.binding.UseOracleRowID {
		locFill, locInk = blendColor(pal.Surface, pal.Green, 0.16), pal.Green
	}
	aaFillRoundRect(dc, p, insetRect(geo.locator, 0, px(6)), px(5), locFill)
	p.textLeft(dc, box(geo.locator.Left+px(8), geo.locator.Top+px(6),
		geo.locator.Right-geo.locator.Left-px(16), px(18)), p.status, locInk,
		ellipsize(dc, p.status, loc, geo.locator.Right-geo.locator.Left-px(16)))
	d.hits.addFocus(geo.locator, act("edit-locator", "", s.id), "定位依据/只读原因")

	// 行数上限。
	rowsLabel := "行数: " + editTableRowLimitLabel(d.editTableRowLimit(s))
	aaStrokeRoundRect(dc, p, geo.rows, px(5), pal.Border, 1)
	p.textCenter(dc, geo.rows, p.status, pal.Text2, ellipsize(dc, p.status, rowsLabel, geo.rows.Right-geo.rows.Left-px(10)))
	d.hits.addFocus(geo.rows, act("edit-rows", "", s.id), "行数上限（200/1000/5000/不限）")

	// 执行。
	aaFillRoundRect(dc, p, geo.run, px(5), pal.Accent)
	p.textCenter(dc, geo.run, p.status, pal.AccentOnFill, "执行")
	d.hits.addFocus(geo.run, act("edit-run", "", s.id), "执行查询 (F5)")

	// 折叠/展开 SQL。
	toggleLabel := "折叠 SQL"
	if state.binding.SQLCollapsed {
		toggleLabel = "展开 SQL"
	}
	aaStrokeRoundRect(dc, p, geo.toggle, px(5), pal.Border, 1)
	p.textCenter(dc, geo.toggle, p.status, pal.Text2, toggleLabel)
	d.hits.addFocus(geo.toggle, act("edit-toggle-sql", "", s.id), "折叠/展开 SQL 窗格")

	// 右侧动作组（第 2/3 批接线；本批一律禁用，仅占位与 Tooltip）。
	n := editTableDirty(s)
	labels := []string{"＋ 新增", "－ 删除", "预览 SQL", "↩ 回滚", "提交 (" + itoaSmall(n) + ")"}
	kinds := []string{"edit-add-row", "edit-del-row", "edit-preview", "edit-rollback", "edit-commit"}
	editable := !state.readOnly && state.reason == "" && !state.loading && state.loaded
	for i, r := range geo.actions {
		enabled := editable && i < 2
		if i >= 2 {
			enabled = n > 0
		}
		if i == 2 || i == 4 {
			// 预览/提交留给第 3 批：仅在可点击态给出轻提示。
			enabled = n > 0
		}
		ink := pal.Disabled
		if enabled {
			ink = pal.Text2
			if i == 4 {
				ink = pal.AccentText
			}
			if i == 0 {
				aaFillRoundRect(dc, p, r, px(5), pal.AccentSoft)
			}
			d.hits.add(r, act(kinds[i], "", s.id), labels[i])
		} else {
			d.hits.add(r, act("edit-action-disabled", itoaSmall(i), s.id), labels[i]+"（不可用）")
		}
		aaStrokeRoundRect(dc, p, r, px(5), pal.Border, 1)
		p.textCenter(dc, r, p.status, ink, labels[i])
	}
}

// ellipsize 按可用宽度裁剪文本并追加省略号。
func ellipsize(dc uintptr, font uintptr, text string, width int32) string {
	if width <= 0 {
		return ""
	}
	if textWidth(dc, font, text) <= width {
		return text
	}
	runes := []rune(text)
	for len(runes) > 1 {
		runes = runes[:len(runes)-1]
		if textWidth(dc, font, string(runes)+"…") <= width {
			return string(runes) + "…"
		}
	}
	return string(runes)
}

// editDialectOfDriver 把驱动展示名映射为 sqlident 方言键。
func editDialectOfDriver(driver string) string {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sql server", "sqlserver", "mssql":
		return sqlident.MSSQL
	case "mysql", "mariadb":
		return sqlident.MySQL
	case "oracle":
		return sqlident.Oracle
	default:
		return sqlident.Postgres
	}
}

// editTableDiscardConfirm 是"未提交改动"确认（测试可注入）。
var editTableDiscardConfirm = func(owner uintptr, message string) bool {
	return wapi.MessageBoxW(owner, message, "放弃未提交的修改",
		wapi.MB_YesNo|wapi.MB_IconWarning|wapi.MB_DefButton2) == wapi.ID_YES
}

// editTableDirty 返回本标签的待提交行数。
func editTableDirty(s *session) int {
	if s == nil || s.editTable == nil {
		return 0
	}
	s.editTable.staged.ensure()
	return s.editTable.staged.dirtyCount()
}

// editTableConfirmDiscard 在存在未提交改动时请求确认；返回 true 表示继续原操作。
func (d *nativeWindow) editTableConfirmDiscard(s *session, reason string) bool {
	n := editTableDirty(s)
	if n == 0 {
		return true
	}
	if s.editTable.readOnly || s.editTable.reason != "" {
		return true
	}
	msg := "当前编辑标签有 " + itoaSmall(n) + " 行未提交修改。`n" + reason + "将放弃这些修改，是否继续？"
	return editTableDiscardConfirm(d.hwnd, msg)
}

// editTableLoadBase 在查询结果落地后绑定基准行数并清空暂存。
func (d *nativeWindow) editTableLoadBase(s *session) {
	if s == nil || s.editTable == nil {
		return
	}
	baseRows := 0
	if s.result != nil && s.result.raw != nil {
		baseRows = len(s.result.raw.Rows)
	}
	s.editTable.staged.reset(baseRows)
	s.editTable.selectedRow = -1
}

// editTableCellEditable 判断某列是否允许在网格内直改。
func (d *nativeWindow) editTableCellEditable(s *session, colName string) bool {
	st := s.editTable
	if st == nil || st.readOnly || st.reason != "" || st.loading || !st.loaded || s.result == nil {
		return false
	}
	if strings.EqualFold(colName, "__OPSTOOL_ROWID__") {
		return false
	}
	return true
}

// editTableAddRow 新增一行（默认全 NULL），选中并聚焦首个可编辑列。
func (d *nativeWindow) editTableAddRow(s *session) {
	if s == nil || s.editTable == nil || s.editTable.readOnly || s.editTable.reason != "" || s.editTable.loading || !s.editTable.loaded {
		d.setToast("当前网格不可编辑")
		return
	}
	st := s.editTable
	st.staged.ensure()
	row := st.staged.addRow()
	st.selectedRow = row
	d.invalidate()
	// 聚焦首个可编辑列：优先复用既有单 EDIT 输入层。
	if hit, ok := d.editTableFirstEditableHit(s, row); ok {
		d.startGridCellInput(hit)
	}
}

// editTableDeleteSelected 对当前选中行切换删除标记（新增行直接移除）。
func (d *nativeWindow) editTableDeleteSelected(s *session) {
	if s == nil || s.editTable == nil || s.editTable.readOnly || s.editTable.reason != "" || s.editTable.loading || !s.editTable.loaded {
		d.setToast("当前网格不可编辑")
		return
	}
	st := s.editTable
	row := st.selectedRow
	if row < 0 {
		d.setToast("请先选中一行")
		return
	}
	d.finishGridCellInput(true)
	st.staged.ensure()
	st.staged.toggleDeleteRow(row)
	if row >= st.staged.baseRows {
		st.selectedRow = -1
	}
	d.invalidate()
}

// editTableRollbackNow 立即回滚全部本地暂存。
func (d *nativeWindow) editTableRollbackNow(s *session) {
	if s == nil || s.editTable == nil {
		return
	}
	d.finishGridCellInput(true)
	s.editTable.staged.ensure()
	s.editTable.staged.rollback()
	s.editTable.selectedRow = -1
	d.setToast("已回滚全部未提交修改")
	d.invalidate()
}

// editTableFirstEditableHit 返回新增行首个可编辑列的命中（若已渲染）。
func (d *nativeWindow) editTableFirstEditableHit(s *session, row int) (hitRegion, bool) {
	var best hitRegion
	found := false
	for _, region := range d.hits.regions {
		if region.action.kind != "result-cell" || region.action.resultRow.sourceIndex != row {
			continue
		}
		if !d.editTableCellEditable(s, region.action.a) {
			continue
		}
		if !found || region.rect.Left < best.rect.Left {
			best, found = region, true
		}
	}
	return best, found
}

// editTableHitsOrdered 返回当前网格已注册的可编辑单元格（按行、列升序）。
func (d *nativeWindow) editTableHitsOrdered(s *session) []hitRegion {
	out := make([]hitRegion, 0, len(d.hits.regions))
	for _, region := range d.hits.regions {
		if region.action.kind != "result-cell" {
			continue
		}
		if s == nil || d.app.currentSession() != s {
			continue
		}
		if !d.editTableCellEditable(s, region.action.a) {
			continue
		}
		out = append(out, region)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := out[i].action.resultRow.sourceIndex, out[j].action.resultRow.sourceIndex
		if ri != rj {
			return ri < rj
		}
		return out[i].rect.Left < out[j].rect.Left
	})
	return out
}
