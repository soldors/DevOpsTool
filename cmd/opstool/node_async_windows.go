package main

// node_async_windows.go · 对象级异步元数据查询（参数、依赖、数据字典）。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

func (d *nativeWindow) nodeReadTarget(n *explorerNode) (core.Target, bool) {
	if d.live == nil || d.live.assets == nil || d.live.creds == nil || n == nil {
		return core.Target{}, false
	}
	rec, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		return core.Target{}, false
	}
	target := rec.Target()
	if n.entry.Database != "" {
		target.Database = n.entry.Database
	}
	target.Schema = n.entry.Schema
	target.ReadOnly = true
	return target, true
}

// streamNodeRows 在已经确认的节点目标上读取结果。
func (d *nativeWindow) streamNodeRows(ctx context.Context, n *explorerNode, query string, fn func(cols, row []string) error) error {
	target, ok := d.nodeReadTarget(n)
	if !ok {
		return fmt.Errorf("无活动连接")
	}
	return d.live.streamCatalogRows(ctx, target, query, fn)
}

func (live *liveWorkbench) streamCatalogRows(ctx context.Context, target core.Target, query string, fn func(cols, row []string) error) error {
	secrets, err := live.creds.Resolve(ctx, target.CredentialRef)
	if err != nil {
		return err
	}
	if target.Driver == core.DriverMSSQL {
		_, err := mssql.New().StreamQuery(ctx, target, secrets, query, fn)
		return err
	}
	if target.Driver == core.DriverMySQL {
		_, err := mysql.New().StreamQuery(ctx, target, secrets, query, fn)
		return err
	}
	if target.Driver == core.DriverOracle {
		_, err := oracle.New().StreamQuery(ctx, target, secrets, query, fn)
		return err
	}
	_, err = postgres.New().StreamQuery(ctx, target, secrets, query, fn)
	return err
}

// generateCallWithParams 按目录身份查询参数并生成调用草稿。
func (d *nativeWindow) generateCallWithParams(n *explorerNode) {
	d.generateTypedRoutineCall(n, false)
}

func (d *nativeWindow) generateTypedRoutineCall(n *explorerNode, copySQL bool) {
	mode := "draft"
	if copySQL {
		mode = "copy"
	}
	d.loadRoutineInvocation(n, mode)
}

func (d *nativeWindow) loadRoutineInvocation(n *explorerNode, mode string) {
	if n == nil {
		return
	}
	if !d.hasSQLExplorer() {
		d.setToast("需连接数据库后才能生成调用模板")
		return
	}
	node := *n
	target, ok := d.nodeReadTarget(&node)
	if !ok {
		d.setToast("连接不可用，无法生成调用模板")
		return
	}
	dialect := sqlident.Normalize(string(target.Driver))
	// OID 缺失（部分方言/手工刷新节点）时不能静默返回：退化为无参模板并明确提示。
	if node.entry.OID == 0 && (dialect == sqlident.Postgres || dialect == sqlident.MSSQL) {
		if node.entry.Kind == browse.ExplorerFunction {
			d.setToast("无法确认函数身份，请刷新对象树后重试")
			return
		}
		kind := "PROCEDURE"
		if node.entry.Kind == browse.ExplorerFunction {
			kind = "FUNCTION"
		}
		text, _, invocation := routineTemplate(dialect, node.entry, kind, nil)
		s := d.newExplorerQuery(node.asset, node.entry.Database, "调用 "+node.entry.Name, text)
		s.routine = &routineDraft{node: node, key: d.routineHistoryKey(&node), invocation: invocation}
		d.setToast("未取到参数元数据，已生成无参调用模板，请按需补充参数")
		return
	}
	live := d.live
	sql := routineCatalogSQL(dialect, node.entry)
	key := d.routineHistoryKey(&node)
	source := d.app.currentSession()
	ctx, cancel := context.WithTimeout(d.live.ctx, 25*time.Second)
	d.setToast("正在读取参数元数据…")
	go func() {
		defer cancel()
		var params []routineParameter
		var kind string
		err := live.streamCatalogRows(ctx, target, sql, func(_ []string, row []string) error {
			if len(row) != 4 {
				return fmt.Errorf("参数目录没有返回完整身份")
			}
			kind = strings.TrimSpace(row[0])
			if row[2] != "" {
				params = append(params, routineParameter{name: row[1], typ: row[2], mode: row[3]})
			}
			return nil
		})
		d.postToUI(func() {
			if d.app.currentSession() != source || d.app.module != moduleSQL || key != d.routineHistoryKey(&node) {
				return
			}
			if err != nil {
				d.setToast("读取参数失败：" + err.Error())
				return
			}
			if kind == "" {
				d.setToast("无法读取对象参数，请刷新目录")
				return
			}
			text, _, invocation := routineTemplate(dialect, node.entry, kind, params)
			if mode == "execute" {
				d.promptFunctionArguments(&node, target, kind, params, text)
				return
			}
			if mode == "copy" {
				d.copyWithToast(text, "已复制调用模板")
				return
			}
			s := d.newExplorerQuerySchema(node.asset, target.Database, node.entry.Schema, "调用 "+node.entry.Name, text)
			s.routine = &routineDraft{node: node, key: key, invocation: invocation}
			d.setToast(fmt.Sprintf("已生成调用草稿（%d 个参数）", len(params)))
		})
	}()
}

// dependencyRow 依赖项。
type dependencyRow struct {
	Type     string
	Name     string
	Relation browse.ExplorerEntry
}

type dependencyState struct {
	Active       bool
	NodeID       string
	AssetID      string
	Database     string
	Schema       string
	Loading      bool
	Object       string
	ReferencedBy []dependencyRow
	DependsOn    []dependencyRow
	Message      string
	ForeignKeys  bool
	epoch        uint64
}

// fetchDependencies 双向依赖并写入右侧详情栏。
func (d *nativeWindow) fetchDependencies(n *explorerNode) {
	if n == nil || !d.hasSQLExplorer() {
		d.setToast("需连接数据库以读取依赖")
		return
	}
	node := *n
	n = &node
	target, ok := d.nodeReadTarget(n)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	live, session := d.live, d.app.currentSession()
	d.dependencyEpoch++
	epoch := d.dependencyEpoch
	if d.modal.kind != modalDeps {
		d.closeModal()
	}
	d.clearInspectorSelection()
	d.deps = dependencyState{Active: true, Loading: true, Object: n.label, epoch: epoch,
		NodeID: n.id, AssetID: n.asset, Database: n.entry.Database, Schema: n.entry.Schema}
	if !d.openDepsModal() {
		d.invalidate()
	}
	dialect := sqlident.Normalize(string(target.Driver))
	queries := []string{
		sqlident.DependencySQL(dialect, n.entry.Schema, n.entry.Name, true),
		sqlident.DependencySQL(dialect, n.entry.Schema, n.entry.Name, false),
	}
	var evidenceNote string
	if n.entry.Kind == browse.ExplorerProcedure {
		queries[0], queries[1] = procedureDependencyQueries(dialect, n.entry)
	} else if hasObjectMenu(n) {
		queries[0], queries[1], evidenceNote = explorerObjectDependencies(dialect, n.entry)
	}
	ctx, cancel := context.WithTimeout(live.ctx, 25*time.Second)
	go func() {
		defer cancel()
		var referenced, depends []dependencyRow
		var loadErr error
		for i, q := range queries {
			if q == "" {
				continue
			}
			loadErr = live.streamCatalogRows(ctx, target, q, func(cols, row []string) error {
				item := dependencyRow{}
				for j, c := range cols {
					if j >= len(row) {
						continue
					}
					lc := strings.ToLower(c)
					switch {
					case strings.Contains(lc, "schema"):
						if row[j] != "" {
							item.Name = row[j] + "." + item.Name
						}
					case strings.Contains(lc, "name"):
						item.Name += row[j]
					case strings.Contains(lc, "type"):
						item.Type = row[j]
					}
				}
				if item.Name == "" {
					item.Name = strings.Join(row, " · ")
				}
				if i == 0 {
					referenced = append(referenced, item)
				} else {
					depends = append(depends, item)
				}
				return nil
			})
			if loadErr != nil {
				break
			}
		}
		d.postToUI(func() {
			if d.app.currentSession() != session || !d.deps.Active || d.deps.epoch != epoch {
				return
			}
			d.deps.Loading = false
			current, ok := d.nodeReadTarget(n)
			switch {
			case !ok || targetIdentity(current) != targetIdentity(target):
				d.deps.Message = "连接已变化，请重新读取依赖"
				d.invalidateDepsModal()
				return
			case loadErr != nil:
				d.deps.Message = "依赖查询失败：" + loadErr.Error()
				d.invalidateDepsModal()
				return
			}
			d.deps.ReferencedBy = referenced
			d.deps.DependsOn = depends
			if n.entry.Kind == browse.ExplorerProcedure && dialect == sqlident.MySQL {
				d.deps.Message = "MySQL 使用可见过程源码查找潜在调用方。动态 SQL 与外部调用不会出现在目录中。"
			} else if len(referenced) == 0 && len(depends) == 0 {
				d.deps.Message = "未发现可见的依赖关系。 " + evidenceNote
			} else {
				d.deps.Message = evidenceNote
			}
			d.invalidateDepsModal()
		})
	}()
}

// exportDictionaryCatalog 一次性从目录拉取数据字典并导出 CSV/Markdown。
func (d *nativeWindow) exportDictionaryCatalog(n *explorerNode) {
	if n == nil {
		return
	}
	path := d.saveFileDialog("导出数据字典", "数据字典.csv")
	if path == "" {
		return
	}
	dialect := d.nodeDialect(n)
	sql := sqlident.DictionarySQL(dialect, n.entry.Schema)
	d.setToast("正在拉取数据字典…")
	go func() {
		var rows []sqlident.DictionaryColumn
		err := d.streamNodeRows(d.live.ctx, n, sql, func(cols, row []string) error {
			item := sqlident.DictionaryColumn{}
			for i, c := range cols {
				if i >= len(row) {
					continue
				}
				lc := strings.ToLower(c)
				switch {
				case strings.Contains(lc, "schema"):
					item.Table = row[i] + "."
				case strings.Contains(lc, "table") && !strings.Contains(lc, "schema"):
					item.Table += row[i]
				case strings.Contains(lc, "column"):
					item.Column = row[i]
				case strings.Contains(lc, "type"):
					item.Type = row[i]
				case strings.Contains(lc, "null"):
					item.Nullable = row[i]
				case strings.Contains(lc, "default"):
					item.Default = row[i]
				case strings.Contains(lc, "comment"):
					item.Comment = row[i]
				}
			}
			rows = append(rows, item)
			return nil
		})
		d.postToUI(func() {
			if err != nil {
				d.setToast("读取数据字典失败：" + err.Error())
				return
			}
			var body string
			if strings.HasSuffix(strings.ToLower(path), ".md") {
				body = sqlident.FormatDictionaryMarkdown(rows)
			} else {
				body = sqlident.FormatDictionaryCSV(rows)
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				d.setToast("写入失败：" + err.Error())
				return
			}
			d.setToast(fmt.Sprintf("已导出数据字典（%d 列）", len(rows)))
		})
	}()

}

// searchHit 全局搜索结果。
type searchHit struct {
	Kind       string
	Qualified  string
	Name       string
	Detail     string
	Keyword    string
	Database   string
	Schema     string
	ObjectName string
	ParentName string
	ObjectID   uint32
}

// openGlobalSearch 打开 760x520 全局搜索弹窗。
func (d *nativeWindow) openGlobalSearch(n *explorerNode) {
	if n == nil {
		return
	}
	d.showModal(modalSearch, "全局搜索 · 表 / 列 / 源码", d.nodeContextLabel(n), "", "", false, "", "", "打开", nil)
	if !d.modal.open {
		return
	}
	d.modal.searchNode = n
}

// scheduleGlobalSearch 250ms 防抖。
func (d *nativeWindow) scheduleGlobalSearch() {
	m := &d.modal
	if m.kind != modalSearch || m.searchNode == nil {
		return
	}
	if m.searchTimer != nil {
		m.searchTimer.Stop()
	}
	m.searchTimer = time.AfterFunc(250*time.Millisecond, func() {
		d.postToUI(func() { d.runGlobalSearch() })
	})
}

// runGlobalSearch 执行搜索并刷新弹窗列表。
func (d *nativeWindow) runGlobalSearch() {
	m := &d.modal
	if !m.open || m.kind != modalSearch || m.searchNode == nil {
		return
	}
	m.searchSeq++
	seq := m.searchSeq
	keyword := strings.TrimSpace(d.modalValue())
	if keyword == "" {
		m.searchHits = nil
		invalidatePopup(m.hwnd, nil)
		return
	}
	n := m.searchNode
	dialect := d.nodeDialect(n)
	f := m.searchFilters
	sql := sqlident.SearchSQL(dialect, keyword, f[0], f[1], f[2], false)
	m.searchBusy = true
	invalidatePopup(m.hwnd, nil)
	go func() {
		var hits []searchHit
		err := d.streamNodeRows(d.live.ctx, n, sql, func(cols, row []string) error {
			hit := searchHit{Keyword: keyword}
			for i, c := range cols {
				if i >= len(row) {
					continue
				}
				switch strings.ToLower(c) {
				case "kind":
					hit.Kind = row[i]
				case "qualified":
					hit.Qualified = row[i]
				case "name":
					hit.Name = row[i]
				case "detail":
					hit.Detail = row[i]
				case "database_name":
					hit.Database = row[i]
				case "schema_name":
					hit.Schema = row[i]
				case "object_name":
					hit.ObjectName = row[i]
				case "parent_name":
					hit.ParentName = row[i]
				case "object_id":
					if id, err := strconv.ParseUint(strings.TrimSpace(row[i]), 10, 32); err == nil {
						hit.ObjectID = uint32(id)
					}
				}
			}
			hits = append(hits, hit)
			return nil
		})
		d.postToUI(func() {
			m = &d.modal
			if !m.open || m.kind != modalSearch || m.searchSeq != seq {
				return
			}
			m.searchBusy = false
			if err != nil {
				d.setToast("搜索失败：" + err.Error())
				return
			}
			m.searchHits = hits
			m.searchSel = 0
			invalidatePopup(m.hwnd, nil)
		})
	}()
}

// paintSearch 绘制搜索弹窗内容。
func (d *nativeWindow) paintSearch(dc uintptr, r wapi.RECT, p nativePainter, pal wsPalette, px func(int32) int32) {
	m := &d.modal
	p.textLeft(dc, box(px(24), px(14), r.Right-px(64), px(24)), p.panelTitle, pal.Text, m.title)
	pillW := min(r.Right-px(72), textWidth(dc, p.status, m.subtitle)+px(20))
	pill := box(px(24), px(44), pillW, px(24))
	aaFillRoundRect(dc, p, pill, px(12), pal.Surface2)
	aaStrokeRoundRect(dc, p, pill, px(12), pal.Border, 1)
	p.textLeft(dc, box(pill.Left+px(10), pill.Top, pill.Right-pill.Left-px(20), pill.Bottom-pill.Top), p.status, pal.Text2, m.subtitle)

	// 范围胶囊：全部 / 表与视图 / 列名 / 源码。
	labels := []string{"全部", "表与视图", "列名", "过程与函数源码"}
	m.chipRects = [4]wapi.RECT{}
	x := int32(px(24))
	for i, label := range labels {
		w := textWidth(dc, p.status, label) + px(20)
		chip := box(x, px(116), w, px(24))
		m.chipRects[i] = chip
		active := (i == 0 && m.searchAll) || (i > 0 && !m.searchAll && m.searchFilters[i-1])
		if active {
			aaFillRoundRect(dc, p, chip, px(12), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, chip, px(12), pal.Accent, 1)
			p.textCenter(dc, chip, p.status, pal.Accent, label)
		} else {
			aaStrokeRoundRect(dc, p, chip, px(12), pal.Border, 1)
			p.textCenter(dc, chip, p.status, pal.Text3, label)
		}
		x = chip.Right + px(6)
	}

	top := int32(px(152))
	bottom := r.Bottom - px(64)
	left := box(px(20), top, px(370), bottom-top)
	right := box(px(402), top, r.Right-px(422), bottom-top)
	p.roundRect(dc, left, px(6), pal.Surface2)
	p.roundRect(dc, right, px(6), pal.Surface2)
	if m.searchBusy {
		p.textLeft(dc, box(left.Left+px(10), left.Top+px(8), left.Right-left.Left-px(20), px(20)), p.status, pal.Text3, "正在搜索…")
	}
	rowH := px(46)
	visible := int((left.Bottom - left.Top - px(8)) / rowH)
	if visible < 1 {
		visible = 1
	}
	maxScroll := max(0, len(m.searchHits)-visible)
	m.searchScroll = max(0, min(m.searchScroll, maxScroll))
	if m.searchSel < m.searchScroll {
		m.searchScroll = m.searchSel
	} else if m.searchSel >= m.searchScroll+visible {
		m.searchScroll = m.searchSel - visible + 1
	}
	m.searchScroll = max(0, min(m.searchScroll, maxScroll))
	m.searchRects = make([]wapi.RECT, len(m.searchHits))
	for i := m.searchScroll; i < len(m.searchHits) && i < m.searchScroll+visible; i++ {
		hit := m.searchHits[i]
		row := box(left.Left+px(4), left.Top+px(4)+int32(i-m.searchScroll)*rowH, left.Right-left.Left-px(8), rowH-px(4))
		m.searchRects[i] = row
		if i == m.searchSel {
			aaFillRoundRect(dc, p, row, px(5), pal.AccentSoft)
		}
		badge := box(row.Left+px(6), row.Top+px(6), px(30), px(18))
		aaFillRoundRect(dc, p, badge, px(4), pal.Surface3)
		p.textCenter(dc, badge, p.status, pal.Text2, truncateStr(hit.Kind, 4))
		p.textLeft(dc, box(row.Left+px(42), row.Top+px(2), row.Right-row.Left-px(48), px(20)), p.body, pal.Text, hit.Qualified)
		detail := hit.Detail
		if detail == "" {
			detail = hit.Name
		}
		p.textLeft(dc, box(row.Left+px(42), row.Top+px(20), row.Right-row.Left-px(48), px(18)), p.status, pal.Text3, detail)
	}
	if len(m.searchHits) == 0 && !m.searchBusy {
		p.textLeft(dc, box(left.Left+px(10), left.Top+px(8), left.Right-left.Left-px(20), px(20)), p.status, pal.Text3, "输入关键字开始搜索（表 / 列 / 源码）")
	}
	m.searchBar.SetDPI(d.dpi)
	m.searchBar.Vertical = true
	m.searchBar.SetMetrics(int64(visible), int64(len(m.searchHits)), int64(m.searchScroll))
	if m.searchBar.Visible {
		m.searchBar.SetTrack(box(left.Right-px(7), left.Top+px(4), px(4), left.Bottom-left.Top-px(8)))
		m.searchBar.Draw(p, dc, pal.Surface2, d.app.theme.dark)
	}
	// 右侧详情预览。
	preview := "选中左侧结果查看详情"
	if m.searchSel >= 0 && m.searchSel < len(m.searchHits) {
		hit := m.searchHits[m.searchSel]
		preview = hit.Kind + " · " + hit.Qualified + "\n\n" + hit.Detail + "\n\nEnter / 双击打开定义或预览。"
	}
	p.textWrapped(dc, box(right.Left+px(10), right.Top+px(8), right.Right-right.Left-px(20), right.Bottom-right.Top-px(16)), p.table, pal.Text2, preview)
	// 底部快捷键提示 + 按钮。
	p.textLeft(dc, box(px(24), r.Bottom-px(50), r.Right-px(260), px(20)), p.status, pal.Text3, "↑↓ 选择 · Enter 定位/打开 · Esc 关闭")
	btnY := r.Bottom - px(52)
	okR := box(r.Right-px(24)-px(88), btnY, px(88), px(32))
	noR := box(okR.Left-px(8)-px(76), btnY, px(76), px(32))
	m.okRect, m.noRect = okR, noR
	if m.hover == 0 {
		aaFillRoundRect(dc, p, noR, px(6), pal.Surface2)
	}
	aaStrokeRoundRect(dc, p, noR, px(6), pal.Border, 1)
	p.textCenter(dc, noR, p.bodyStrong, pal.Text2, "取消")
	aaFillRoundRect(dc, p, okR, px(6), pal.Accent)
	p.textCenter(dc, okR, p.bodyStrong, themeWhite, "打开")
}

// runImport 是唯一生产导入路径：预检 → 确认 → 运行，全部由 Core 事务入口完成。
func (d *nativeWindow) runImport(n *explorerNode, table, schema string, source datatransfer.SourceOptions, mapping []datatransfer.ColumnMapping, newColumns []datatransfer.NewColumn, mode datatransfer.ImportMode, clear bool, batch int, perBatch bool, total int) {
	if d.live == nil || n == nil {
		return
	}
	wizardMode := d.modal.open && d.modal.kind == modalWizard
	expectedHeaders := append([]string(nil), d.modal.wizardHeaders...)
	expectedFingerprint := d.modal.wizardPreviewFingerprint
	expectedSignature := d.modal.wizardPreviewSignature
	expectedTableFingerprint := d.modal.wizardPreviewTableFingerprint
	transaction := condImportTransaction(mode, perBatch)
	target, ok := d.importTargetForNode(n)
	if !ok {
		d.failImport("连接不存在", nil)
		return
	}
	// 本次运行只使用这一份目标快照：Preflight、Confirm、Validate 与 RunImport
	// 都基于同一快照，期间资产被修改也不会让后半程换到另一个连接。
	currentSignature := wizardImportSignatureFor(&d.modal, table, schema, target)
	ctx, cancel := context.WithCancel(d.live.ctx)
	d.wizardRunSeq++
	runSeq := d.wizardRunSeq
	countText := "流式读取"
	if total >= 0 {
		countText = fmt.Sprintf("共 %d 行", total)
	}
	subtitle := fmt.Sprintf("%s · 目标 %s.%s · %s", d.nodeContextLabel(n), schema, table, countText)
	if wizardMode {
		d.modal.wizardBusy = true
		d.modal.onCancel = cancel
		d.modal.progressDone, d.modal.progressSkip = 0, 0
		d.modal.wizardStaged, d.modal.wizardCommitted = 0, 0
		d.modal.wizardFailed, d.modal.wizardUnknown = 0, 0
		d.modal.wizardTerminal = ""
		d.modal.wizardPhase = datatransfer.ImportPreparing
		d.modal.wizardLog = append(d.modal.wizardLog, "预检："+subtitle)
		invalidatePopup(d.modal.hwnd, nil)
	} else {
		d.showModal(modalProgress, "导入数据", subtitle, "", "", false, "", "", "", nil)
		if d.modal.open {
			d.modal.onCancel = cancel
		}
	}
	go func() {
		defer cancel()
		secrets, err := d.live.creds.Resolve(ctx, target.CredentialRef)
		if err != nil {
			d.postToUI(func() { d.failImport("无法读取连接凭据", nil, runSeq) })
			return
		}
		var inspector datatransfer.TargetInspector
		var runner datatransfer.ImportRunner
		closeAdapter := func() {}
		if d.importInspector != nil && d.importRunner != nil {
			inspector, runner = d.importInspector, d.importRunner
		} else if target.Driver == core.DriverMSSQL {
			a := mssql.New()
			inspector, runner, closeAdapter = a, a, func() { a.Close() }
		} else {
			a := postgres.New()
			inspector, runner, closeAdapter = a, a, func() { _ = a.Close(context.Background()) }
		}
		defer closeAdapter()
		plan, err := datatransfer.Preflight(ctx, inspector, secrets, datatransfer.PreflightOptions{
			Source: source, Target: target, Schema: schema, Table: table, Mode: mode,
			Mapping: mapping, NewColumns: newColumns,
			PreviewLimit: 50, BatchRows: batch,
			EmptyStrings: datatransfer.EmptyAsNull,
			Transaction:  transaction,
		})
		if err != nil {
			d.postToUI(func() { d.failImport("预检失败", err, runSeq) })
			return
		}
		if plan.SourceFingerprint() != expectedFingerprint || currentSignature != expectedSignature ||
			(expectedTableFingerprint != "" && plan.TableFingerprint() != expectedTableFingerprint) {
			summary := importApprovalSummary(target, schema, table, transaction, plan.TableFingerprint())
			d.postToUI(func() {
				m := &d.modal
				if !m.open || m.kind != modalWizard || d.wizardRunSeq != runSeq {
					return
				}
				preview := plan.Preview()
				m.wizardHeaders = plan.Headers()
				m.wizardPreview = make([][]string, len(preview))
				for i := range preview {
					m.wizardPreview[i] = append([]string(nil), preview[i].Values...)
				}
				m.wizardPreviewFingerprint = plan.SourceFingerprint()
				m.wizardPreviewSignature = currentSignature
				m.wizardPreviewTableFingerprint = plan.TableFingerprint()
				m.wizardPlan, m.wizardConfirm = plan, nil
				m.wizardBusy = false
				m.wizardTerminal = fmt.Sprintf("[需确认] 目标、源内容、表结构或导入设置已变化（%s），预览已刷新，请再次点击“开始导入”", summary)
				m.wizardLog = append(m.wizardLog, m.wizardTerminal)
				invalidatePopup(m.hwnd, nil)
			})
			return
		}
		if headers := plan.Headers(); !sameImportHeaders(headers, expectedHeaders) {
			d.postToUI(func() { d.failImport("源文件表头已变化，请关闭向导重新选择文件", nil, runSeq) })
			return
		}
		confirmation, err := plan.Confirm(target, clear)
		if err != nil {
			d.postToUI(func() { d.failImport("确认失败", err, runSeq) })
			return
		}
		if err := plan.ValidateTarget(target); err != nil {
			d.postToUI(func() { d.failImport("目标校验失败", err, runSeq) })
			return
		}
		if err := plan.ValidateSource(); err != nil {
			d.postToUI(func() { d.failImport("源文件校验失败，请重新预检", err, runSeq) })
			return
		}
		description, err := inspector.InspectImportTable(ctx, target, secrets, schema, table)
		if err != nil {
			d.postToUI(func() { d.failImport("目标表检查失败", err, runSeq) })
			return
		}
		if err := plan.ValidateTable(description); err != nil {
			d.postToUI(func() { d.failImport("目标表结构已变化，请重新预检", err, runSeq) })
			return
		}
		if err := plan.ValidateConfirmation(confirmation, target); err != nil {
			d.postToUI(func() { d.failImport("确认已失效，请重新确认", err, runSeq) })
			return
		}
		d.postToUI(func() {
			m := &d.modal
			if !m.open || m.kind != modalWizard || d.wizardRunSeq != runSeq {
				return
			}
			m.wizardPlan = plan
			m.wizardConfirm = confirmation
			m.wizardPreviewTableFingerprint = plan.TableFingerprint()
			m.wizardHeaders = plan.Headers()
			preview := plan.Preview()
			m.wizardPreview = make([][]string, len(preview))
			for i := range preview {
				m.wizardPreview[i] = append([]string(nil), preview[i].Values...)
			}
			planID := plan.ID()
			m.wizardLog = append(m.wizardLog, fmt.Sprintf("预检通过：%d 行 · 空行 %d · 计划 %x · %s · 表结构 %s",
				plan.RowRange().Count, plan.BlankRows(), planID[:4], importTransactionShort(plan.Transaction()),
				shortTableFingerprint(plan.TableFingerprint())))
			invalidatePopup(m.hwnd, nil)
		})
		result, runErr := runner.RunImport(ctx, datatransfer.ImportRequest{Plan: plan, Confirmation: confirmation, Secrets: secrets},
			func(p datatransfer.ImportProgress) {
				d.postToUI(func() {
					m := &d.modal
					if !m.open || m.kind != modalWizard || d.wizardRunSeq != runSeq {
						return
					}
					m.wizardPhase = p.Phase
					m.progressDone, m.progressSkip = p.RowsRead, p.RowsSkipped
					m.wizardStaged, m.wizardCommitted = p.RowsStaged, p.RowsCommitted
					m.wizardFailed, m.wizardUnknown = p.RowsFailed, p.RowsUnknown
					invalidatePopup(m.hwnd, nil)
				})
			})
		d.postToUI(func() { d.finishImport(n, result, runErr, runSeq) })
	}()
}

// finishImport 发布唯一终态；不把进度回包当作成功。
func (d *nativeWindow) finishImport(n *explorerNode, result datatransfer.ImportResult, runErr error, seq ...int) {
	if len(seq) > 0 && d.wizardRunSeq != seq[0] {
		return
	}
	text := importTerminalText(result, runErr)
	m := &d.modal
	if m.open && m.kind == modalWizard {
		m.wizardBusy = false
		m.wizardTerminal = text
		m.wizardLog = append(m.wizardLog, text)
		invalidatePopup(m.hwnd, nil)
		if runErr == nil && result.State == datatransfer.ImportSucceeded {
			d.refreshNodeParent(n)
		}
		if s := d.app.currentSession(); s != nil {
			s.batchLog = append(s.batchLog, m.wizardLog...)
			s.view.resultTab = resultTabMessages
			d.revealResultPane(s)
			d.invalidate()
		}
		return
	}
	d.closeModal()
	d.setToast(text)
	if runErr == nil && result.State == datatransfer.ImportSucceeded {
		d.refreshNodeParent(n)
	}
}

func (d *nativeWindow) failImport(prefix string, err error, seq ...int) {
	if len(seq) > 0 && d.wizardRunSeq != seq[0] {
		return
	}
	text := prefix
	if err != nil {
		text += "：" + importSafeError(err)
	}
	d.finishImportResultText(text)
}

func (d *nativeWindow) finishImportResultText(text string) {
	m := &d.modal
	if m.open && m.kind == modalWizard {
		m.wizardBusy = false
		m.wizardTerminal = text
		m.wizardLog = append(m.wizardLog, text)
		invalidatePopup(m.hwnd, nil)
		return
	}
	d.closeModal()
	d.setToast(text)
}

func condImportTransaction(mode datatransfer.ImportMode, perBatch bool) datatransfer.TransactionMode {
	if mode == datatransfer.ModeAppend && perBatch {
		return datatransfer.TransactionPerBatch
	}
	return datatransfer.TransactionFull
}

// wizardTransaction 返回当前向导选项实际会使用的事务模式；与 startWizardImport
// 传给 Core 的选择保持一致。
func wizardTransaction(m *modalDialog) datatransfer.TransactionMode {
	if m == nil {
		return datatransfer.TransactionFull
	}
	mode := datatransfer.ModeCreate
	if m.wizardAppend {
		mode = datatransfer.ModeAppend
		if m.wizardClear {
			mode = datatransfer.ModeReplace
		}
	}
	return condImportTransaction(mode, !m.wizardTx)
}

func importTransactionShort(tx datatransfer.TransactionMode) string {
	if tx == datatransfer.TransactionPerBatch {
		return "逐批提交"
	}
	return "完整事务"
}

func importTransactionSemantics(tx datatransfer.TransactionMode) string {
	if tx == datatransfer.TransactionPerBatch {
		return "逐批提交（每批独立提交，取消或失败不会回滚已提交批次）"
	}
	return "完整事务（取消或失败回滚本次写入）"
}

func shortTableFingerprint(fingerprint string) string {
	if len(fingerprint) > 12 {
		return fingerprint[:12]
	}
	return fingerprint
}

func sameImportHeaders(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if strings.TrimSpace(left[i]) != strings.TrimSpace(right[i]) {
			return false
		}
	}
	return true
}

// importTerminalText 把 Core 终态映射为唯一 UI 文案，明确未知/部分成功。
func importTerminalText(result datatransfer.ImportResult, err error) string {
	counts := fmt.Sprintf("读取 %d · 暂存 %d · 提交 %d · 跳过 %d · 失败 %d · 未知 %d",
		result.RowsRead, result.RowsStaged, result.RowsCommitted, result.RowsSkipped, result.RowsFailed, result.RowsUnknown)
	switch result.Transaction {
	case datatransfer.TransactionCommitUnknown:
		return "[未知] 提交结果未知，请独立核对目标表（" + counts + "）"
	case datatransfer.TransactionRollbackUnknown:
		return "[未知] 回滚结果未知，请独立核对目标表（" + counts + "）"
	case datatransfer.TransactionPartialUnknown:
		return "[部分成功] 部分批次结果未知，请独立核对（" + counts + "）"
	case datatransfer.TransactionPartialCommitted:
		return "[部分成功] 已提交部分批次，请核对后继续（" + counts + "）"
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			switch result.Transaction {
			case datatransfer.TransactionRolledBack:
				return "[已取消] 事务已回滚（" + counts + "）"
			case datatransfer.TransactionNotStarted:
				return "[已取消] 未开始写入（" + counts + "）"
			case datatransfer.TransactionPartialCommitted:
				return "[部分成功] 已取消，已提交批次保留，请核对（" + counts + "）"
			case datatransfer.TransactionCommitUnknown:
				return "[未知] 已取消，提交结果未知，请独立核对（" + counts + "）"
			case datatransfer.TransactionRollbackUnknown:
				return "[未知] 已取消，回滚结果未知，请独立核对（" + counts + "）"
			case datatransfer.TransactionPartialUnknown:
				return "[未知] 已取消，部分批次结果未知，请独立核对（" + counts + "）"
			}
			return "[已取消] 请核对目标表（" + counts + "）"
		}
		return "[失败] " + importSafeError(err) + "（" + counts + "）"
	}
	switch result.State {
	case datatransfer.ImportCanceled:
		if result.Transaction == datatransfer.TransactionRolledBack {
			return "[已取消] 事务已回滚（" + counts + "）"
		}
		return "[已取消] 请核对目标表（" + counts + "）"
	case datatransfer.ImportSucceeded:
		return "[完成] 已提交 " + fmt.Sprint(result.RowsCommitted) + " 行（" + counts + "）"
	}
	return "[失败] 导入未完成（" + counts + "）"
}

// importSafeError 只暴露 Core 分类文案，不回显驱动原文或凭据。
func importSafeError(err error) string {
	var classified *core.Error
	if errors.As(err, &classified) && classified.Message != "" {
		return classified.Message
	}
	if errors.Is(err, context.Canceled) {
		return "操作已取消"
	}
	return "导入未完成，请查看诊断"
}

// openImportWizard 打开三步导入向导；只持有前 50 行预览，完整文件在导入时流式读取。
func (d *nativeWindow) openImportWizard(n *explorerNode, path string, headers []string, preview [][]string, sheets []string, delim rune, encoding string, total int) {
	d.showModal(modalWizard, "导入数据向导", d.nodeContextLabel(n), "", "", false, "", "", "下一步", nil)
	if !d.modal.open {
		return
	}
	m := &d.modal
	m.wizardStep = 0
	m.wizardPath = path
	m.wizardNode = n
	m.wizardHeaders = headers
	m.wizardPreview = preview
	m.wizardDelim, m.wizardEncoding, m.wizardTotal = delim, encoding, total
	m.wizardSheets = sheets
	m.wizardSheet = 0
	m.wizardErrCount = 0
	m.wizardBusy = false
	m.wizardLog = nil
	m.wizardLogScroll = 0
	m.wizardSkip = false
	m.wizardClear = false
	m.wizardWrite = false
	m.wizardPlan = nil
	m.wizardConfirm = nil
	m.wizardPreviewTableFingerprint = ""
	m.wizardPhase = datatransfer.ImportPreparing
	m.wizardStaged, m.wizardCommitted = 0, 0
	m.wizardFailed, m.wizardUnknown = 0, 0
	m.wizardTerminal = ""
	m.wizardAppend = n.entry.Kind == browse.ExplorerTable
	m.wizardTypes = d.wizardColumnTypes(n, headers, preview)
	d.resetWizardMapping(m)
	for i := range m.wizardInclude {
		if i < len(m.wizardTargets) && m.wizardTargets[i] == "" && len(headers) > 0 {
			m.wizardTargets[i] = headers[min(i, len(headers)-1)]
		}
	}
	m.wizardRename = -1
	defaultName := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	wapi.SendMessageW(m.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(defaultName))))
	m.wizardBatch = 500
	m.wizardTx = true
	if fingerprint, err := datatransfer.FingerprintSource(path); err == nil {
		m.wizardPreviewFingerprint = fingerprint
	}
	m.wizardPreviewSignature = d.wizardImportSignature(m, defaultName)
	invalidatePopup(m.hwnd, nil)
}

// resetWizardMapping 初始化源列到目标列的映射；追加模式优先用目标表已加载的列。
func (d *nativeWindow) resetWizardMapping(m *modalDialog) {
	headers := m.wizardHeaders
	m.wizardInclude = make([]bool, len(headers))
	m.wizardTargets = make([]string, len(headers))
	m.wizardMap = make([]int, len(headers))
	for i := range headers {
		m.wizardInclude[i] = true
		m.wizardTargets[i] = headers[i]
		m.wizardMap[i] = i
	}
	if !m.wizardAppend {
		return
	}
	targets := d.wizardTableColumns(m.wizardNode)
	if len(targets) == 0 {
		return
	}
	m.wizardTargets = targets
	m.wizardMap = make([]int, len(targets))
	m.wizardInclude = make([]bool, len(targets))
	for i := range m.wizardInclude {
		m.wizardInclude[i] = true
	}
	for i, target := range targets {
		idx := -1
		for j, h := range headers {
			if strings.EqualFold(strings.TrimSpace(h), strings.TrimSpace(target)) {
				idx = j
				break
			}
		}
		m.wizardMap[i] = idx
	}
	m.wizardTypes = make([]string, len(targets))
	for i := range targets {
		m.wizardTypes[i] = "TEXT"
	}
}

// wizardTableColumns 读取表节点下已加载的列（表 → 列分组 → 列）。
func (d *nativeWindow) wizardTableColumns(n *explorerNode) []string {
	sess := d.app.currentSession()
	if sess == nil || n == nil {
		return nil
	}
	var targets []string
	for _, childID := range n.children {
		cn := sess.explorer.nodes[childID]
		if cn == nil {
			continue
		}
		if cn.entry.Kind == browse.ExplorerColumn {
			targets = append(targets, cn.entry.Name)
			continue
		}
		if cn.request.Kind != browse.ExplorerColumn {
			continue
		}
		for _, colID := range cn.children {
			if col := sess.explorer.nodes[colID]; col != nil && col.entry.Kind == browse.ExplorerColumn {
				targets = append(targets, col.entry.Name)
			}
		}
	}
	return targets
}

// wizardColumnTypes 用预览行推断列类型（最多 500 行，预览通常只有 50 行）。
func (d *nativeWindow) wizardColumnTypes(n *explorerNode, headers []string, preview [][]string) []string {
	types := make([]string, len(headers))
	dialect := ""
	if n != nil {
		dialect = d.nodeDialect(n)
	}
	if dialect == "" {
		dialect = "postgres"
	}
	sample := preview
	if len(sample) > 500 {
		sample = sample[:500]
	}
	for i := range headers {
		vals := make([]string, 0, len(sample))
		for _, row := range sample {
			if i < len(row) {
				vals = append(vals, row[i])
			}
		}
		types[i] = datatransfer.ColumnSQLType(dialect, datatransfer.InferColumnType(vals), 64)
	}
	return types
}

// startWizardImport 从向导启动 Core 预检/确认/运行；文件不会整表读入内存。
func (d *nativeWindow) startWizardImport() {
	m := &d.modal
	if m.wizardNode == nil {
		return
	}
	table := strings.TrimSpace(d.modalValue())
	if table == "" {
		d.setToast("请输入目标表名")
		return
	}
	if !m.wizardWrite {
		d.setToast("请勾选“允许本次导入写入目标”后再开始")
		return
	}
	n := m.wizardNode
	schema := d.wizardImportSchema(n)
	mapping := make([]datatransfer.ColumnMapping, len(m.wizardHeaders))
	newColumns := make([]datatransfer.NewColumn, 0, len(m.wizardHeaders))
	if m.wizardAppend {
		for i, target := range m.wizardTargets {
			if i >= len(m.wizardInclude) || !m.wizardInclude[i] {
				continue
			}
			src := -1
			if i < len(m.wizardMap) {
				src = m.wizardMap[i]
			}
			if src < 0 || src >= len(mapping) {
				continue
			}
			if mapping[src].TargetColumn != "" {
				d.setToast("同一源列不能映射到多个目标列")
				return
			}
			mapping[src] = datatransfer.ColumnMapping{TargetColumn: target}
		}
	} else {
		for i := range m.wizardHeaders {
			if i >= len(m.wizardInclude) || !m.wizardInclude[i] {
				continue
			}
			name := m.wizardHeaders[i]
			if i < len(m.wizardTargets) && strings.TrimSpace(m.wizardTargets[i]) != "" {
				name = strings.TrimSpace(m.wizardTargets[i])
			}
			mapping[i] = datatransfer.ColumnMapping{TargetColumn: name}
			typ := datatransfer.TypeText
			if i < len(m.wizardTypes) {
				typ = importColumnEnum(m.wizardTypes[i])
			}
			newColumns = append(newColumns, datatransfer.NewColumn{Name: name, Type: typ, MaxLength: 200})
		}
	}
	mapped := false
	for _, item := range mapping {
		if item.TargetColumn != "" {
			mapped = true
			break
		}
	}
	if !mapped {
		d.setToast("至少选择一列导入")
		return
	}
	mode := datatransfer.ModeCreate
	clear := false
	if m.wizardAppend {
		mode = datatransfer.ModeAppend
		if m.wizardClear {
			mode, clear = datatransfer.ModeReplace, true
		}
	}
	sheet := ""
	if m.wizardSheet >= 0 && m.wizardSheet < len(m.wizardSheets) {
		sheet = m.wizardSheets[m.wizardSheet]
	}
	source := datatransfer.SourceOptions{Path: m.wizardPath, Sheet: sheet,
		Encoding: m.wizardEncoding, Delimiter: m.wizardDelim}
	d.runImport(n, table, schema, source, mapping, newColumns, mode, clear, m.wizardBatch, !m.wizardTx, -1)
}

// importColumnEnum 把向导展示的 SQL 类型映射回 Core 推断类别。
func importColumnEnum(sqlType string) datatransfer.ColumnType {
	upper := strings.ToUpper(strings.TrimSpace(sqlType))
	switch {
	case strings.HasPrefix(upper, "BIGINT"), strings.HasPrefix(upper, "INT"):
		return datatransfer.TypeInteger
	case strings.HasPrefix(upper, "DECIMAL"), strings.HasPrefix(upper, "NUMERIC"), strings.HasPrefix(upper, "NUMBER"):
		return datatransfer.TypeDecimal
	case strings.HasPrefix(upper, "DATETIME"), strings.HasPrefix(upper, "TIMESTAMP"):
		return datatransfer.TypeDateTime
	case upper == "DATE":
		return datatransfer.TypeDate
	}
	return datatransfer.TypeText
}

func defaultImportSchema(dialect string) string {
	if sqlident.Normalize(dialect) == sqlident.MSSQL {
		return "dbo"
	}
	return "public"
}

// nextWizardSheet 切换 XLSX 工作表并只重新加载预览。
func (d *nativeWindow) nextWizardSheet() {
	m := &d.modal
	if len(m.wizardSheets) <= 1 {
		return
	}
	next := (m.wizardSheet + 1) % len(m.wizardSheets)
	header, rows, _, _, err := datatransfer.PreviewImport(m.wizardPath, m.wizardSheets[next], 50)
	if err != nil {
		d.setToast("读取工作表失败：" + err.Error())
		return
	}
	m.wizardSheet = next
	m.wizardHeaders = header
	m.wizardPreview = rows
	m.wizardTypes = d.wizardColumnTypes(m.wizardNode, header, rows)
	d.resetWizardMapping(m)
	if fingerprint, err := datatransfer.FingerprintSource(m.wizardPath); err == nil {
		m.wizardPreviewFingerprint = fingerprint
	}
	m.wizardPreviewSignature = d.wizardImportSignature(m, strings.TrimSpace(d.modalValue()))
	invalidatePopup(m.hwnd, nil)
}

// importTargetForNode 冻结本次导入使用的完整目标；只读取资产元数据，不解析
// 凭据值。调用方必须在启动后台任务前取一次，并让整个运行复用该快照。
func (d *nativeWindow) importTargetForNode(n *explorerNode) (core.Target, bool) {
	if d == nil || d.live == nil || d.live.assets == nil || n == nil {
		return core.Target{}, false
	}
	rec, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		return core.Target{}, false
	}
	target := rec.Target()
	if n.entry.Database != "" {
		target.Database = n.entry.Database
	}
	// 导入是显式写入口：仅在本次请求快照上清除只读位，资产与普通查询
	// 仍保持只读；未勾选写入授权的调用不会到这里。
	target.ReadOnly = false
	return target, true
}

func (d *nativeWindow) wizardImportSchema(n *explorerNode) string {
	if n != nil {
		if schema := strings.TrimSpace(n.entry.Schema); schema != "" {
			return schema
		}
	}
	return defaultImportSchema(d.nodeDialect(n))
}

func importTargetSummary(target core.Target, schema, table string) string {
	parts := make([]string, 0, 5)
	if target.Driver != "" {
		parts = append(parts, string(target.Driver))
	}
	if target.Host != "" {
		host := target.Host
		if target.Port != 0 {
			host += fmt.Sprintf(":%d", target.Port)
		}
		parts = append(parts, host)
	}
	if target.Database != "" {
		parts = append(parts, target.Database)
	}
	if schema != "" || table != "" {
		parts = append(parts, strings.Trim(schema+"."+table, "."))
	}
	if target.ConnectUser != "" {
		parts = append(parts, "用户 "+target.ConnectUser)
	}
	return strings.Join(parts, " · ")
}

func importApprovalSummary(target core.Target, schema, table string, tx datatransfer.TransactionMode, tableFingerprint string) string {
	parts := []string{importTargetSummary(target, schema, table), importTransactionSemantics(tx)}
	if fp := shortTableFingerprint(tableFingerprint); fp != "" {
		parts = append(parts, "表结构 "+fp)
	}
	return strings.Join(parts, " · ")
}

// wizardTargetSummary 是向导“开始导入”页展示的当前目标，不含任何凭据值。
func (d *nativeWindow) wizardTargetSummary(m *modalDialog) string {
	if m == nil {
		return ""
	}
	target, ok := d.importTargetForNode(m.wizardNode)
	if !ok {
		return ""
	}
	table := strings.TrimSpace(d.modalValue())
	parts := []string{importTargetSummary(target, d.wizardImportSchema(m.wizardNode), table),
		importTransactionShort(wizardTransaction(m))}
	if fp := shortTableFingerprint(m.wizardPreviewTableFingerprint); fp != "" {
		parts = append(parts, "表结构 "+fp)
	}
	return strings.Join(parts, " · ")
}

// wizardImportSignature 兼容测试与向导初始化路径：按当前资产快照计算绑定。
func (d *nativeWindow) wizardImportSignature(m *modalDialog, table string) string {
	if m == nil {
		return ""
	}
	target, _ := d.importTargetForNode(m.wizardNode)
	return wizardImportSignatureFor(m, table, d.wizardImportSchema(m.wizardNode), target)
}

// wizardImportSignatureFor 绑定用户看到的预览、源指纹、工作表、映射、导入
// 模式、清空批准和完整目标。目标包含资产、驱动、主机、端口、数据库、
// schema、表、显式登录身份与凭据引用；凭据值绝不进入签名。
func wizardImportSignatureFor(m *modalDialog, table, schema string, target core.Target) string {
	if m == nil {
		return ""
	}
	sheet := ""
	if m.wizardSheet >= 0 && m.wizardSheet < len(m.wizardSheets) {
		sheet = m.wizardSheets[m.wizardSheet]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "v2\x1f%q\x1f%q\x1f%q\x1f%q\x1f%q\x1f%d\x1f%q\x1f%q\x1f%q\x1f%q\x1f%t\x1f",
		string(target.AssetID), target.AssetName, string(target.Environment), string(target.Driver),
		target.Host, target.Port, target.Database, string(target.CredentialRef),
		target.ConnectUser, target.TLSMode, target.ReadOnly)
	fmt.Fprintf(&b, "%q\x1f%q\x1f%q\x1f%q\x1f%d\x1f%t\x1f%t\x1f%t\x1f",
		schema, table, sheet, m.wizardPath, int(wizardTransaction(m)),
		m.wizardAppend, m.wizardClear, m.wizardWrite)
	for i, h := range m.wizardHeaders {
		include := i < len(m.wizardInclude) && m.wizardInclude[i]
		mappedTarget := ""
		if i < len(m.wizardTargets) {
			mappedTarget = m.wizardTargets[i]
		}
		mapped := -2
		if i < len(m.wizardMap) {
			mapped = m.wizardMap[i]
		}
		typ := ""
		if i < len(m.wizardTypes) {
			typ = m.wizardTypes[i]
		}
		fmt.Fprintf(&b, "%q:%t:%q:%d:%q\x1f", h, include, mappedTarget, mapped, typ)
	}
	return b.String()
}
