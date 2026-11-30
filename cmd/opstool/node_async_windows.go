package main

// node_async_windows.go · 对象级异步元数据查询（参数、依赖、数据字典）。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

// streamNodeRows 在后台用游标读取节点目标上的查询结果。
func (d *nativeWindow) streamNodeRows(ctx context.Context, n *explorerNode, query string, fn func(cols, row []string) error) error {
	if d.live == nil || n == nil {
		return fmt.Errorf("无活动连接")
	}
	rec, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		return fmt.Errorf("连接不存在")
	}
	target := rec.Target()
	if n.entry.Database != "" {
		target.Database = n.entry.Database
	}
	secrets, err := d.live.creds.Resolve(ctx, rec.CredentialRef)
	if err != nil {
		return err
	}
	if target.Driver == core.DriverMSSQL {
		a := mssql.New()
		defer a.Close()
		_, err := a.StreamQuery(ctx, target, secrets, query, fn)
		return err
	}
	a := postgres.New()
	defer func() { _ = a.Close(context.Background()) }()
	_, err = a.StreamQuery(ctx, target, secrets, query, fn)
	return err
}

// generateCallWithParams 查询真实参数并生成调用骨架。
func (d *nativeWindow) generateCallWithParams(n *explorerNode) {
	if n == nil {
		return
	}
	dialect := d.nodeDialect(n)
	sql := sqlident.ParameterSQL(dialect, n.entry.Schema, n.entry.Name)
	d.setToast("正在读取参数元数据…")
	go func() {
		var params []sqlident.Param
		err := d.streamNodeRows(d.live.ctx, n, sql, func(cols, row []string) error {
			p := sqlident.Param{}
			for i, c := range cols {
				if i >= len(row) {
					continue
				}
				lc := strings.ToLower(c)
				switch {
				case strings.Contains(lc, "name"):
					p.Name = row[i]
				case strings.Contains(lc, "type"):
					p.Type = row[i]
				case strings.Contains(lc, "output"), strings.Contains(lc, "mode"), strings.Contains(lc, "in_out"):
					p.Output = strings.Contains(strings.ToUpper(row[i]), "OUT")
				}
			}
			if p.Name != "" && p.Name != "@RETURN_VALUE" {
				params = append(params, p)
			}
			return nil
		})
		d.postToUI(func() {
			if err != nil {
				d.setToast("读取参数失败：" + err.Error())
				return
			}
			isProc := n.entry.Kind == browse.ExplorerProcedure
			text := sqlident.CallTemplate(dialect, n.entry.Schema, n.entry.Name, params, isProc)
			d.newExplorerQuery(n.asset, n.entry.Database, "调用 "+n.entry.Name, text)
			d.setToast(fmt.Sprintf("已生成调用骨架（%d 个参数）", len(params)))
		})
	}()
}

// dependencyRow 依赖项。
type dependencyRow struct {
	Type string
	Name string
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
}

// fetchDependencies 双向依赖并写入右侧详情栏。
func (d *nativeWindow) fetchDependencies(n *explorerNode) {
	if n == nil {
		return
	}
	d.deps = dependencyState{Active: true, Loading: true, Object: n.label,
		NodeID: n.id, AssetID: n.asset, Database: n.entry.Database, Schema: n.entry.Schema}
	d.app.inspector = true
	d.relayout()
	d.invalidate()
	dialect := d.nodeDialect(n)
	queries := []string{
		sqlident.DependencySQL(dialect, n.entry.Schema, n.entry.Name, true),
		sqlident.DependencySQL(dialect, n.entry.Schema, n.entry.Name, false),
	}
	go func() {
		var referenced, depends []dependencyRow
		for i, q := range queries {
			err := d.streamNodeRows(d.live.ctx, n, q, func(cols, row []string) error {
				item := dependencyRow{}
				for j, c := range cols {
					if j >= len(row) {
						continue
					}
					lc := strings.ToLower(c)
					switch {
					case strings.Contains(lc, "schema"):
						item.Name = row[j] + "."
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
			if err != nil {
				d.postToUI(func() { d.setToast("依赖查询失败：" + err.Error()) })
				break
			}
		}
		d.postToUI(func() {
			d.deps.Loading = false
			d.deps.ReferencedBy = referenced
			d.deps.DependsOn = depends
			if len(referenced) == 0 && len(depends) == 0 {
				d.deps.Message = "未发现依赖关系（或当前账号无元数据权限）"
			}
			d.invalidate()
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
	Kind      string
	Qualified string
	Name      string
	Detail    string
	Keyword   string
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
				}
			}
			hits = append(hits, hit)
			return nil
		})
		d.postToUI(func() {
			m = &d.modal
			if !m.open || m.kind != modalSearch {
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
	p.textLeft(dc, box(px(24), px(18), r.Right-px(48), px(24)), p.panelTitle, pal.Text, m.title)
	p.textLeft(dc, box(px(24), px(46), r.Right-px(48), px(20)), p.status, pal.Text3, m.subtitle)
	// 范围胶囊（静态全选提示）
	p.textLeft(dc, box(px(24), px(110), r.Right-px(48), px(18)), p.status, pal.Text3, "范围：表/视图名 · 列名 · 存储过程/函数源码（默认全选）")
	left := box(px(20), px(134), px(410), r.Bottom-px(190))
	right := box(px(442), px(134), r.Right-px(462), r.Bottom-px(190))
	p.roundRect(dc, left, px(6), pal.Surface2)
	p.roundRect(dc, right, px(6), pal.Surface2)
	if m.searchBusy {
		p.textLeft(dc, box(left.Left+px(10), left.Top+px(8), left.Right-left.Left-px(20), px(20)), p.status, pal.Text3, "正在搜索…")
	}
	for i, hit := range m.searchHits {
		if i >= 50 {
			break
		}
		row := box(left.Left+px(4), left.Top+px(4)+int32(i)*px(46), left.Right-left.Left-px(8), px(42))
		if i == m.searchSel {
			aaFillRoundRect(dc, p, row, px(5), pal.AccentSoft)
		}
		badge := box(row.Left+px(6), row.Top+px(6), px(30), px(18))
		aaFillRoundRect(dc, p, badge, px(4), pal.Surface3)
		p.textCenter(dc, badge, p.status, pal.Text2, truncateStr(hit.Kind, 4))
		p.textLeft(dc, box(row.Left+px(42), row.Top+px(2), row.Right-row.Left-px(48), px(20)), p.body, pal.Text, hit.Qualified)
		p.textLeft(dc, box(row.Left+px(42), row.Top+px(20), row.Right-row.Left-px(48), px(18)), p.status, pal.Text3, hit.Detail)
		d.hits.addFocus(row, act("global-hit", "", i), "选择 "+hit.Qualified)
	}
	if len(m.searchHits) == 0 && !m.searchBusy {
		p.textLeft(dc, box(left.Left+px(10), left.Top+px(8), left.Right-left.Left-px(20), px(20)), p.status, pal.Text3, "输入关键字开始搜索（表/列/源码）")
	}
	// 右侧预览
	preview := "选中左侧结果查看详情"
	if m.searchSel >= 0 && m.searchSel < len(m.searchHits) {
		hit := m.searchHits[m.searchSel]
		preview = hit.Kind + " · " + hit.Qualified + "\n\n" + hit.Detail + "\n\n双击/回车打开定义或预览。"
	}
	p.textLeft(dc, box(right.Left+px(10), right.Top+px(8), right.Right-right.Left-px(20), right.Bottom-right.Top-px(16)), p.tableMono, pal.Text2, preview)
	// 底部按钮
	btnY := r.Bottom - px(52)
	okR := box(r.Right-px(24)-px(100), btnY, px(100), px(32))
	noR := box(okR.Left-px(8)-px(76), btnY, px(76), px(32))
	m.okRect, m.noRect = okR, noR
	if m.hover == 0 {
		aaFillRoundRect(dc, p, noR, px(6), pal.Surface2)
	}
	aaStrokeRoundRect(dc, p, noR, px(6), pal.Border, 1)
	p.textCenter(dc, noR, p.bodyStrong, pal.Text2, "取消")
	aaFillRoundRect(dc, p, okR, px(6), pal.Accent)
	p.textCenter(dc, okR, p.bodyStrong, rgb(255, 255, 255), "打开")
}

// runImport 后台流式事务导入：边读边写，内存只保留当前批次；可取消、可跳过坏行。
func (d *nativeWindow) runImport(n *explorerNode, table, createSQL string, headers []string, clear bool, dialect string, batch int, tx bool, skipErrors bool, total int, rows func(yield func(row []string, line int) error) error) {
	if d.live == nil || rows == nil {
		return
	}
	wizardMode := d.modal.open && d.modal.kind == modalWizard
	ctx, cancel := context.WithCancel(d.live.ctx)
	countText := "流式读取"
	if total >= 0 {
		countText = fmt.Sprintf("共 %d 行", total)
	}
	subtitle := fmt.Sprintf("%s · 目标 %s · %s", d.nodeContextLabel(n), table, countText)
	if wizardMode {
		d.modal.wizardBusy = true
		d.modal.onCancel = cancel
		d.modal.progressDone, d.modal.progressSkip, d.modal.progressErr = 0, 0, ""
		d.modal.wizardErrCount = 0
		d.modal.wizardLog = append(d.modal.wizardLog, "开始导入："+subtitle)
		invalidatePopup(d.modal.hwnd, nil)
	} else {
		d.showModal(modalProgress, "导入数据", subtitle, "", "", false, "", "", "", nil)
		if d.modal.open {
			d.modal.onCancel = cancel
		}
	}
	go func() {
		defer cancel()
		qualified := sqlident.QuoteQualified(dialect, n.entry.Schema, table)
		if createSQL != "" {
			if err := d.streamNodeRows(ctx, n, createSQL, func(_, _ []string) error { return nil }); err != nil {
				d.postToUI(func() { d.closeModal(); d.setToast("建表失败：" + err.Error()) })
				return
			}
		}
		if clear {
			if err := d.streamNodeRows(ctx, n, "TRUNCATE TABLE "+qualified+";", func(_, _ []string) error { return nil }); err != nil {
				d.postToUI(func() { d.closeModal(); d.setToast("清空目标表失败：" + err.Error()) })
				return
			}
		}
		rec, ok := d.live.assets.Get(core.AssetID(n.asset))
		if !ok {
			d.postToUI(func() { d.closeModal(); d.setToast("连接不存在") })
			return
		}
		target := rec.Target()
		if n.entry.Database != "" {
			target.Database = n.entry.Database
		}
		secrets, err := d.live.creds.Resolve(ctx, rec.CredentialRef)
		if err != nil {
			d.postToUI(func() { d.closeModal(); d.setToast("无法读取连接凭据") })
			return
		}
		lastLogged, lastSkipped := 0, 0
		progress := func(done, skipped int, msg string) {
			lastSkipped = skipped
			line := msg
			if line == "" && done-lastLogged >= 5000 {
				line = fmt.Sprintf("已写入 %d 行 · 跳过 %d 行", done, skipped)
				lastLogged = done
			}
			d.postToUI(func() {
				if !d.modal.open {
					return
				}
				switch d.modal.kind {
				case modalProgress:
					d.modal.progressDone, d.modal.progressSkip = done, skipped
					if msg != "" {
						d.modal.progressErr = msg
					}
				case modalWizard:
					d.modal.progressDone, d.modal.progressSkip = done, skipped
					if line != "" {
						d.modal.wizardLog = append(d.modal.wizardLog, line)
						if len(d.modal.wizardLog) > 200 {
							d.modal.wizardLog = d.modal.wizardLog[len(d.modal.wizardLog)-200:]
						}
					}
				}
				invalidatePopup(d.modal.hwnd, nil)
			})
		}
		rowError := func(line int, rowErr error) {
			text := importErrorText(line, rowErr)
			d.postToUI(func() {
				if !d.modal.open {
					return
				}
				switch d.modal.kind {
				case modalWizard:
					d.modal.wizardErrCount++
					if d.modal.wizardErrCount <= 100 {
						d.modal.wizardLog = append(d.modal.wizardLog, "[行错误] "+text)
						if len(d.modal.wizardLog) > 200 {
							d.modal.wizardLog = d.modal.wizardLog[len(d.modal.wizardLog)-200:]
						}
					} else if d.modal.wizardErrCount == 101 {
						d.modal.wizardLog = append(d.modal.wizardLog, "[行错误] 后续错误不再逐条显示（最多 100 条）")
					}
				case modalProgress:
					d.modal.progressErr = text
				}
				invalidatePopup(d.modal.hwnd, nil)
			})
		}
		var written int
		if target.Driver == core.DriverMSSQL {
			a := mssql.New()
			defer a.Close()
			written, err = a.ImportRowsStream(ctx, target, secrets, qualified, headers, batch, tx, skipErrors, progress, rowError, rows)
		} else {
			a := postgres.New()
			defer func() { _ = a.Close(context.Background()) }()
			written, err = a.ImportRowsStream(ctx, target, secrets, qualified, headers, batch, tx, skipErrors, progress, rowError, rows)
		}
		d.postToUI(func() {
			if wizardMode && d.modal.open && d.modal.kind == modalWizard {
				d.modal.wizardBusy = false
				switch {
				case ctx.Err() != nil:
					d.modal.wizardLog = append(d.modal.wizardLog, "[已取消] 当前事务已回滚")
				case err != nil:
					d.modal.wizardLog = append(d.modal.wizardLog, "[失败] "+err.Error())
				default:
					d.modal.wizardLog = append(d.modal.wizardLog, fmt.Sprintf("[完成] 写入 %d 行，跳过 %d 行，可关闭向导", written, lastSkipped))
				}
				invalidatePopup(d.modal.hwnd, nil)
				if err == nil && ctx.Err() == nil {
					d.refreshNodeParent(n)
				}
				if s := d.app.currentSession(); s != nil {
					s.batchLog = append(s.batchLog, d.modal.wizardLog...)
					s.view.resultTab = 1
					d.invalidate()
				}
				return
			}
			d.closeModal()
			if ctx.Err() != nil {
				d.setToast("导入已取消，当前事务已回滚")
				return
			}
			if err != nil {
				d.setToast("导入失败：" + err.Error())
				return
			}
			d.setToast(fmt.Sprintf("导入完成：写入 %d 行，跳过 %d 行", written, lastSkipped))
			d.refreshNodeParent(n)
		})
	}()
}

// importErrorText 把单行导入错误压缩为一条可读日志，避免超长驱动报错撑爆界面。
func importErrorText(line int, err error) string {
	text := fmt.Sprintf("源文件第 %d 行：%s", line, err.Error())
	if r := []rune(text); len(r) > 240 {
		return string(r[:240]) + "…"
	}
	return text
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

// startWizardImport 从向导启动流式事务导入；文件不会被整体载入内存。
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
	n := m.wizardNode
	if _, err := os.Stat(m.wizardPath); err != nil {
		d.setToast("源文件不可读取：" + err.Error())
		return
	}
	dialect := d.nodeDialect(n)
	headers := make([]string, 0, len(m.wizardHeaders))
	types := make([]string, 0, len(m.wizardHeaders))
	idxMap := make([]int, 0, len(m.wizardHeaders))
	if m.wizardAppend && len(m.wizardMap) > 0 {
		for i, target := range m.wizardTargets {
			if i >= len(m.wizardInclude) || !m.wizardInclude[i] {
				continue
			}
			headers = append(headers, target)
			idxMap = append(idxMap, m.wizardMap[i])
			if i < len(m.wizardTypes) {
				types = append(types, m.wizardTypes[i])
			} else {
				types = append(types, "TEXT")
			}
		}
	} else {
		for i := range m.wizardHeaders {
			if i < len(m.wizardInclude) && m.wizardInclude[i] {
				name := m.wizardHeaders[i]
				if i < len(m.wizardTargets) && m.wizardTargets[i] != "" {
					name = m.wizardTargets[i]
				}
				headers = append(headers, name)
				types = append(types, m.wizardTypes[i])
				idxMap = append(idxMap, i)
			}
		}
	}
	if len(headers) == 0 {
		d.setToast("至少选择一列导入")
		return
	}
	createSQL := ""
	if n.entry.Kind != browse.ExplorerTable {
		defs := make([]string, 0, len(headers))
		for i, h := range headers {
			defs = append(defs, "  "+sqlident.QuoteIdent(dialect, h)+" "+types[i])
		}
		createSQL = "CREATE TABLE " + sqlident.QuoteQualified(dialect, n.entry.Schema, table) + " (\n" + strings.Join(defs, ",\n") + "\n);"
	}
	sheet := ""
	if m.wizardSheet >= 0 && m.wizardSheet < len(m.wizardSheets) {
		sheet = m.wizardSheets[m.wizardSheet]
	}
	source := func(yield func(row []string, line int) error) error {
		mapRow := func(row []string, line int) error {
			out := make([]string, len(idxMap))
			for i, idx := range idxMap {
				if idx >= 0 && idx < len(row) {
					out[i] = row[idx]
				}
			}
			return yield(out, line)
		}
		if strings.HasSuffix(strings.ToLower(m.wizardPath), ".xlsx") {
			_, err := datatransfer.StreamXLSX(m.wizardPath, sheet, mapRow)
			return err
		}
		stream, err := datatransfer.OpenCSVStream(m.wizardPath)
		if err != nil {
			return err
		}
		defer stream.Close()
		_, err = stream.Read(mapRow)
		return err
	}
	d.runImport(n, table, createSQL, headers, m.wizardClear, dialect, m.wizardBatch, m.wizardTx, m.wizardSkip, m.wizardTotal, source)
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
	invalidatePopup(m.hwnd, nil)
}
