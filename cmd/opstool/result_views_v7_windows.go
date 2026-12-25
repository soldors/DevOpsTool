package main

// result_views_v7_windows.go · 结果面板新增：执行计划 / 耗时趋势 / 底部信息条。

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/sqlstore"
)

// recordQueryDuration 记录一次真实执行耗时（最多保留 12 次）。
func recordQueryDuration(s *session, ms int64) {
	if s == nil {
		return
	}
	s.durations = append(s.durations, ms)
	if len(s.durations) > 12 {
		s.durations = s.durations[len(s.durations)-12:]
	}
}

// chartStats 返回平均值与 P95。
func chartStats(values []int64) (avg, p95 int64) {
	if len(values) == 0 {
		return 0, 0
	}
	var sum int64
	for _, v := range values {
		sum += v
	}
	avg = sum / int64(len(values))
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	idx := int(float64(len(sorted)) * 0.95)
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	p95 = sorted[idx]
	return
}

// chartBarColors 按耗时阈值返回渐变两端色。
func chartBarColors(ms int64, dark bool) (from, to uint32) {
	switch {
	case ms < 100:
		return themeFastQueryDark, themeSuccessMark
	case ms < 500:
		return themeMediumQueryDark, themeWarningMark
	default:
		return themeSlowQueryDark, lightWorkspace.RedHard
	}
}

// paintDurationChart 绘制「耗时趋势」：时间 + 柱状条 + 耗时。
func (d *nativeWindow) paintDurationChart(dc uintptr, r wapi.RECT, s *session) {
	p, pal, px := d.painter, d.ws(), d.px
	if s == nil || len(s.durations) == 0 {
		drawEmptyState(dc, p, d.painter.col(), r, "暂无执行记录", "运行查询后展示最近 12 次耗时趋势。")
		return
	}
	padX, padY := px(22), px(18)
	timeW, valueW := px(82), px(78)
	maxMS := int64(1)
	for _, v := range s.durations {
		if v > maxMS {
			maxMS = v
		}
	}
	y := r.Top + padY
	barH := px(9)
	n := len(s.durations)
	first := int32(0)
	trackLeft := r.Left + padX + timeW + px(8)
	trackRight := r.Right - padX - valueW - px(8)
	for i, ms := range s.durations {
		rowH := barH + px(11)
		if y+rowH > r.Bottom-px(42) {
			break
		}
		stamp := time.Now().Add(-time.Duration(n-1-i) * time.Second).Format("15:04:05")
		p.textLeft(dc, box(r.Left+padX, y-px(2), timeW, px(14)), p.tableMono, pal.Text3, stamp)
		track := box(trackLeft, y, max(px(10), trackRight-trackLeft), barH)
		aaFillRoundRect(dc, p, track, barH/2, pal.Surface3)
		w := int32(0)
		if maxMS > 0 {
			w = int32(float64(track.Right-track.Left) * float64(ms) / float64(maxMS))
		}
		if w > 0 {
			from, to := chartBarColors(ms, pal.Dark)
			aaFillRoundRect(dc, p, box(track.Left, y, max(px(4), w), barH), barH/2, from)
			if w > px(6) {
				aaFillRoundRect(dc, p, box(track.Left, y, max(px(4), w-px(2)), barH/2), barH/2, to)
			}
		}
		p.textRight(dc, box(r.Right-padX-valueW, y-px(3), valueW, px(15)), p.tableMono, pal.Text2, fmt.Sprintf("%d ms", ms))
		y += rowH
		first++
	}
	_ = first
	// 底部虚线 + 统计摘要
	footerY := r.Bottom - px(34)
	for x := r.Left + padX; x < r.Right-padX; x += px(6) {
		p.hLine(dc, x, footerY, px(3), pal.Border)
	}
	avg, p95 := chartStats(s.durations)
	p.textLeft(dc, box(r.Left+padX, footerY+px(6), r.Right-r.Left-padX*2, px(18)), p.table,
		pal.Text3, fmt.Sprintf("最近 %d 次执行 · 平均 %d ms · P95 %d ms", len(s.durations), avg, p95))
}

// planLineColor 按执行计划行内容着色。
func planLineColor(line string, pal wsPalette) (uint32, bool) {
	lower := strings.ToLower(line)
	for _, op := range []string{"nested loop", "hash join", "merge join", "index scan", "seq scan", "table scan", "bitmap", "sort", "aggregate", "limit", "explain"} {
		if strings.Contains(lower, op) {
			if pal.Dark {
				return themeSyntaxCallDark, true
			}
			return themeSyntaxCall, true
		}
	}
	for _, stat := range []string{"cost=", "rows=", "planning time", "execution time", "width="} {
		if strings.Contains(lower, stat) {
			return pal.Text3, false
		}
	}
	return pal.Text2, false
}

// paintPlanView 绘制「执行计划」文本与语法着色。
func (d *nativeWindow) paintPlanView(dc uintptr, r wapi.RECT, s *session) {
	p, pal, px := d.painter, d.ws(), d.px
	if s == nil || strings.TrimSpace(s.planText) == "" {
		drawEmptyState(dc, p, d.painter.col(), r, "暂无执行计划", "点击工具栏「解释计划」查看查询执行树。")
		return
	}
	padX, padY := px(20), px(16)
	lineH := px(24)
	y := r.Top + padY
	lines := strings.Split(strings.ReplaceAll(cleanSQLServerPlanText(s.planText), "\r\n", "\n"), "\n")
	saved, _, _ := gdiSaveDC.Call(dc)
	defer gdiRestoreDC.Call(dc, saved)
	gdiIntersectClipRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	for _, line := range lines {
		if y+lineH > r.Bottom-px(8) {
			break
		}
		color, bold := planLineColor(line, pal)
		font := p.tableMono
		if bold {
			font = p.code
		}
		p.textLeft(dc, box(r.Left+padX, y, r.Right-r.Left-padX*2, lineH), font, color, line)
		y += lineH
	}
}

// explainSQLFor 按驱动生成执行计划查询（不改变用户 SQL）。
func explainSQLFor(a *asset, sqlText string) string {
	stmt := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sqlText), ";"))
	if a == nil {
		return "EXPLAIN " + stmt + ";"
	}
	switch a.driver {
	case "mssql":
		return "SET SHOWPLAN_TEXT ON;\n" + stmt + ";\nSET SHOWPLAN_TEXT OFF;"
	case "oracle":
		return "EXPLAIN PLAN FOR " + stmt + ";\nSELECT * FROM TABLE(DBMS_XPLAN.DISPLAY);"
	case "mysql":
		if strings.HasPrefix(strings.ToLower(stmt), "select") {
			return "EXPLAIN FORMAT=TREE " + stmt + ";"
		}
	}
	return "EXPLAIN (ANALYZE false, COSTS true) " + stmt + ";"
}

// explainCurrent 执行当前语句的执行计划并切到「执行计划」页签。
// formatPlanSnapshot 将数据库返回的执行计划结果集格式化为等宽文本。
// SHOWPLAN_ALL 会返回 StmtText/PhysicalOp/EstimateRows/TotalSubtreeCost 等多列；
// SHOWPLAN_TEXT/PostgreSQL 通常只有一列，直接逐行保留。
func formatPlanSnapshot(snap *core.ResultSnapshot) string {
	if snap == nil || len(snap.Rows) == 0 {
		return ""
	}
	names := make([]string, len(snap.Columns))
	for i, col := range snap.Columns {
		names[i] = col.Name
	}
	index := make(map[string]int, len(names))
	for i, name := range names {
		index[strings.ToLower(name)] = i
	}
	cell := func(row core.Row, name string) string {
		if i, ok := index[strings.ToLower(name)]; ok && i < len(row) {
			return strings.TrimSpace(row[i].Text)
		}
		return ""
	}
	var b strings.Builder
	if len(names) > 1 && hasColumn(index, "physicalop") {
		b.WriteString("算子  │  逻辑  │  预估行  │  子树开销\n")
		b.WriteString("──────────────────────────────────────────────\n")
		for _, row := range snap.Rows {
			physical := cell(row, "PhysicalOp")
			if physical == "" {
				physical = cell(row, "StmtText")
			}
			indent := ""
			if stmt := cell(row, "StmtText"); stmt != "" {
				n := len(stmt) - len(strings.TrimLeft(stmt, " "))
				indent = strings.Repeat("  ", min(6, n/2))
			}
			parts := []string{indent + physical, cell(row, "LogicalOp"), cell(row, "EstimateRows"), cell(row, "TotalSubtreeCost")}
			b.WriteString(strings.Join(parts, "  │  "))
			b.WriteByte('\n')
		}
	} else {
		if len(names) > 1 {
			b.WriteString(strings.Join(names, "  │  "))
			b.WriteByte('\n')
			b.WriteString(strings.Repeat("─", min(120, len(strings.Join(names, "  │  ")))))
			b.WriteByte('\n')
		}
		for _, row := range snap.Rows {
			parts := make([]string, 0, len(row))
			for _, c := range row {
				if c.Text != "" {
					parts = append(parts, strings.TrimSpace(c.Text))
				}
			}
			if len(parts) == 1 {
				b.WriteString(parts[0])
			} else {
				b.WriteString(strings.Join(parts, "  │  "))
			}
			b.WriteByte('\n')
		}
	}
	if snap.Truncated {
		b.WriteString("\n[执行计划已截断] ")
		b.WriteString(snap.Notice)
	}
	return b.String()
}

var planLongFloatRE = regexp.MustCompile(`\d+\.\d{5,}`)

// cleanSQLServerPlanText formats noisy floating-point estimates to at most 4 decimals
// and merges adjacent duplicate operator columns without altering tree structure.
func cleanSQLServerPlanText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = planLongFloatRE.ReplaceAllStringFunc(text, func(tok string) string {
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			return tok
		}
		s := strconv.FormatFloat(math.Round(v*10000)/10000, 'f', 4, 64)
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
		if s == "" || strings.HasSuffix(s, "-") {
			return "0"
		}
		return s
	})
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		sep := ""
		if strings.Contains(line, "  │  ") {
			sep = "  │  "
		} else if strings.Contains(line, " | ") {
			sep = " | "
		}
		if sep == "" {
			continue
		}
		parts := strings.Split(line, sep)
		dedup := parts[:0]
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" && len(dedup) > 0 && strings.TrimSpace(dedup[len(dedup)-1]) == trimmed {
				continue
			}
			dedup = append(dedup, part)
		}
		lines[i] = strings.Join(dedup, sep)
	}
	return strings.Join(lines, "\n")
}

func hasColumn(index map[string]int, name string) bool {
	_, ok := index[strings.ToLower(name)]
	return ok
}

func (d *nativeWindow) explainCurrent() {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	text := s.text
	if pane, ok := d.panes[s.id]; ok && pane != nil {
		text = pane.GetText()
	}
	if strings.TrimSpace(text) == "" {
		d.setToast("SQL 为空，无法解释")
		return
	}
	// 立刻切到「执行计划」页签并展示加载态，避免"点击无反应"的静默体验。
	s.planText = "正在生成执行计划…"
	s.planSequence++
	planID := fmt.Sprintf("plan-%d", s.planSequence)
	s.planRunID = planID
	s.view.resultTab = resultTabPlan
	d.revealResultPane(s)
	d.invalidate()

	if target, ok := d.liveSQLTarget(s); ok && d.live != nil && d.live.queries != nil {
		// 四方言统一走 Explain（MSSQL SHOWPLAN / MySQL EXPLAIN / Oracle DBMS_XPLAN / PG EXPLAIN）。
		sessionID := s.id
		timeout := d.queryTimeout()
		go func() {
			snap, err := d.live.queries.ExplainWithTimeout(d.live.ctx, target, text, timeout)
			d.postToUI(func() {
				cur := d.sessionByID(sessionID)
				if cur == nil || cur.planRunID != planID {
					return
				}
				cur.planRunID = ""
				if err != nil {
					cur.planText = "执行计划失败\n\n" + err.Error()
					cur.view.resultTab = resultTabPlan
					d.setToast("解释计划失败：" + err.Error())
					d.invalidate()
					return
				}
				cur.planText = formatPlanSnapshot(snap)
				if strings.TrimSpace(cur.planText) == "" {
					cur.planText = "数据库未返回执行计划节点。"
				}
				d.endGridDrag()
				d.gridScrollbarLeaveHover()
				d.closeContextMenu()
				cur.view.resultTab = resultTabPlan
				d.setToast(fmt.Sprintf("已生成执行计划（%d 个算子）", len(snap.Rows)))
				d.invalidate()
			})
		}()
		return
	}
	// 未绑定在线连接：明确告知，绝静默吞点击。
	s.planRunID = ""
	s.planText = "解释计划需要已连接的数据库。\n请先在工具栏选择在线连接后重试。"
	s.view.resultTab = resultTabPlan
	d.setToast("解释计划需要已连接的数据库，请先绑定在线连接")
	d.invalidate()
}

// saveCurrentSnippet 打开 520px 片段弹窗；保存成功后把当前编辑器基线置为干净。
// snippetTextForSave 始终从激活 Scintilla 读取最新文本；有单行/多行选区时优先选区。
func (d *nativeWindow) snippetTextForSave(s *session) string {
	if s == nil {
		return ""
	}
	// 必须直接向 Scintilla 取"当前最新"文本（有选区取选区，否则取全文）：
	// 编辑器经格式化/大小写/注释改动后 tab.text 可能是旧内容。
	if pane, ok := d.panes[s.id]; ok && pane != nil {
		if text := pane.SelectedOrAllText(); strings.TrimSpace(text) != "" {
			return text
		}
		return pane.GetText()
	}
	return s.text
}

func (d *nativeWindow) saveCurrentSnippet() {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	text := d.snippetTextForSave(s)
	if strings.TrimSpace(text) == "" {
		d.setToast("没有可保存的 SQL")
		return
	}
	dialect := "any"
	if a := d.app.assetFor(s.assetID); a != nil && a.driver != "" {
		dialect = strings.ToLower(a.driver)
	}
	seed := sqlstore.FavoriteItem{
		Kind: sqlstore.FavoriteKindSnippet, Title: deriveSnippetTitle(text), Group: "未分组",
		Dialect: dialect, SQL: text, ConnID: s.assetID, ConnName: d.nodeAssetName(s.assetID),
		Database: s.queryDatabase,
	}
	sessionID := s.id
	d.openSnippetDialogWithCallback(seed, func(item sqlstore.FavoriteItem) {
		cur := d.sessionByID(sessionID)
		if cur == nil {
			return
		}
		full := cur.text
		if pane, ok := d.panes[cur.id]; ok && pane != nil {
			full = pane.GetText()
		}
		cur.savedHash = sessionTextHash(full)
		cur.savedEmpty = strings.TrimSpace(full) == ""
		cur.dirty = false
		cur.sourceKind = 2
		cur.sourcePath = item.Path
	})
}

// formatCompactCount 紧凑计数：<1000 精确；<10000 一位小数 k；>=10000 整数 k。
// truncated 为真时追加 "+"（表示受预览上限截断）。
func formatCompactCount(count int, truncated bool) string {
	if count <= 0 {
		return ""
	}
	suffix := ""
	if truncated {
		suffix = "+"
	}
	switch {
	case count < 1000:
		return fmt.Sprintf("%d%s", count, suffix)
	case count < 10000:
		v := float64(count) / 1000
		if v == float64(int(v)) {
			return fmt.Sprintf("%dk%s", int(v), suffix)
		}
		return fmt.Sprintf("%.1fk%s", v, suffix)
	default:
		return fmt.Sprintf("%dk%s", count/1000, suffix)
	}
}
