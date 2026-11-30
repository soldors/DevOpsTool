package main

// explorer_phase2_windows.go · 运行 SQL 文件 / 目录查询 / 导入导出等运维入口。

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/wapi/wutil"

	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

func (d *nativeWindow) openSqlFile(n *explorerNode) {
	path := wutil.OpenFile(int(d.hwnd), []string{"SQL 文件(*.sql)", "*.sql", "所有文件(*.*)", "*.*"}, "")
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		d.setToast("读取 SQL 文件失败")
		return
	}
	script, enc := sqlident.DecodeScript(raw)
	batches := sqlident.SplitBatches(d.nodeDialect(n), script)
	ctx := d.explorerCtx
	if n != nil && n.asset != "" {
		ctx = tabContext{ConnID: n.asset, Database: n.entry.Database, Schema: n.entry.Schema}
	}
	preview := fmt.Sprintf("文件: %s\n目标: %s\n批次: %d（%s）", path, d.nodeContextLabel(n), len(batches), enc)
	d.showModal(modalInput, "运行 SQL 文件", "确认执行范围与选项", filepath.Base(path), "遇错立即停止", true, preview, "", "开始执行", func(_ string, stopOnError bool) {
		ns := d.newExplorerQuery(ctx.ConnID, ctx.Database, filepath.Base(path), script)
		if ns == nil {
			return
		}
		ns.savedHash = sessionTextHash(script)
		ns.dirty = false
		d.startScriptBatch(ns, batches, script, stopOnError, filepath.Base(path))
		d.setToast(fmt.Sprintf("已开始执行 %s（%s，%d 批）", filepath.Base(path), enc, len(batches)))
	})
	if d.modal.open {
		d.modal.altLabel = "仅载入编辑器"
		d.modal.onAlt = func(string) {
			d.newExplorerQuery(ctx.ConnID, ctx.Database, filepath.Base(path), script)
			d.setToast("已载入脚本（未执行）")
		}
	}
}

func (d *nativeWindow) catalogSQL(n *explorerNode, kind string) string {
	dialect := d.nodeDialect(n)
	switch kind {
	case "server-status":
		return sqlident.ServerStatusSQL(dialect)
	case "process-list":
		return sqlident.SessionListSQL(dialect)
	case "tablespace":
		return sqlident.TableSpaceSQL(dialect)
	case "dependencies":
		return sqlident.DependencySQL(dialect, n.entry.Schema, n.entry.Name, true)
	}
	return ""
}
func (d *nativeWindow) runCatalogSQL(n *explorerNode, kind, title string) {
	sql := d.catalogSQL(n, kind)
	if sql == "" {
		d.setToast("当前方言暂不支持该查询")
		return
	}
	d.runMaintenance(n, title, sql, true)
}

func (d *nativeWindow) globalSearch(n *explorerNode) {
	dialect := d.nodeDialect(n)
	d.showModal(modalInput, "全局搜索列名 / 源码", "在 "+d.nodeContextLabel(n)+" 中搜索（表/列/源码）", "", "", false, sqlident.SearchSQL(dialect, "keyword", true, true, true, false), "", "搜索", func(value string, _ bool) {
		kw := strings.TrimSpace(value)
		if kw == "" {
			d.setToast("请输入搜索关键字")
			return
		}
		d.runMaintenance(n, "搜索 "+kw, sqlident.SearchSQL(dialect, kw, true, true, true, false), true)
	})
}

func (d *nativeWindow) exportResultInsert() {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		d.setToast("请先执行查询并选中结果")
		return
	}
	table := "export_table"
	d.showModal(modalInput, "导出为 INSERT SQL", "将当前结果导出为 INSERT 语句", table, "", false,
		"INSERT INTO [export_table] (...) VALUES (...);", "", "选择保存位置", func(value string, _ bool) {
			name := strings.TrimSpace(value)
			if name == "" {
				name = table
			}
			dialect := sqlident.Normalize("")
			if a := d.app.assetFor(s.assetID); a != nil {
				dialect = sqlident.Normalize(a.driver)
			}
			cols := make([]string, 0, len(s.result.columns))
			for _, col := range s.result.columns {
				cols = append(cols, sqlident.QuoteIdent(dialect, col.label))
			}
			var b strings.Builder
			order := visibleRowOrder(s.result, s.view)
			values := make([]string, 0, len(cols))
			for _, idx := range order {
				values = values[:0]
				for _, col := range s.result.columns {
					v := d.resultCellText(s.result, idx, col.key)
					values = append(values, "'"+strings.ReplaceAll(v, "'", "''")+"'")
				}
				b.WriteString("INSERT INTO " + sqlident.QuoteQualified(dialect, "", name) + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(values, ", ") + ");\n")
			}
			path := d.saveFileDialog("导出 INSERT SQL", "result-insert.sql")
			if path == "" {
				return
			}
			if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
				d.setToast("导出失败：" + err.Error())
				return
			}
			d.setToast(fmt.Sprintf("已导出 %d 条 INSERT 语句", len(order)))
		})
}

func (d *nativeWindow) exportResultXLSX() {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		d.setToast("请先执行查询并选中结果")
		return
	}
	path := d.saveFileDialog("导出 Excel", "查询结果.xlsx")
	if path == "" {
		return
	}
	if err := writeStreamingXLSX(path, s.result, s.view); err != nil {
		d.setToast("导出失败：" + err.Error())
		return
	}
	d.setToast("已导出 Excel：" + filepath.Base(path))
}

// writeSimpleXLSX 用 archive/zip 手写最小可用 xlsx（inlineStr）。
func writeSimpleXLSX(path string, res *resultSnapshot, view viewState) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	add := func(name, body string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(body))
		return err
	}
	files := map[string]string{
		"[Content_Types].xml":        `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels":                `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Result" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
	}
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	cell := func(ref, value string) string {
		value = strings.ReplaceAll(strings.ReplaceAll(value, "&", "&amp;"), "<", "&lt;")
		return `<c r="` + ref + `" t="inlineStr"><is><t>` + value + `</t></is></c>`
	}
	colName := func(i int) string {
		name := ""
		for i >= 0 {
			name = string(rune('A'+i%26)) + name
			i = i/26 - 1
		}
		return name
	}
	sheet.WriteString(`<row r="1">`)
	for i, col := range res.columns {
		sheet.WriteString(cell(fmt.Sprintf("%s1", colName(i)), col.label))
	}
	sheet.WriteString(`</row>`)
	order := visibleRowOrder(res, view)
	for r, idx := range order {
		sheet.WriteString(fmt.Sprintf(`<row r="%d">`, r+2))
		for i, col := range res.columns {
			v := resultCellTextStatic(res, idx, col.key)
			sheet.WriteString(cell(fmt.Sprintf("%s%d", colName(i), r+2), v))
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	files["xl/worksheets/sheet1.xml"] = sheet.String()
	for name, body := range files {
		if err := add(name, body); err != nil {
			zw.Close()
			return err
		}
	}
	return zw.Close()
}

func resultCellTextStatic(res *resultSnapshot, idx int, key string) string {
	if res == nil || idx < 0 || idx >= len(res.rows) {
		return ""
	}
	return res.rows[idx][key]
}

func (d *nativeWindow) importCSV(n *explorerNode) {
	path := wutil.OpenFile(int(d.hwnd), []string{"CSV 文件(*.csv)", "*.csv", "所有文件(*.*)", "*.*"}, "")
	if path == "" {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		d.setToast("读取 CSV 失败")
		return
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) < 2 {
		d.setToast("CSV 格式不正确")
		return
	}
	dialect := d.nodeDialect(n)
	table := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	d.showModal(modalInput, "导入数据 (CSV)", "导入 "+filepath.Base(path)+" 到新表", table, "", false,
		"CREATE TABLE ...; INSERT INTO ...;", "", "开始导入", func(value string, _ bool) {
			name := strings.TrimSpace(value)
			if name == "" {
				d.setToast("请输入目标表名")
				return
			}
			var b strings.Builder
			b.WriteString(sqlident.CreateTableTemplateSQL(dialect, n.entry.Schema, name))
			b.WriteString("\n")
			cols := rows[0]
			colNames := make([]string, 0, len(cols))
			for _, c := range cols {
				colNames = append(colNames, sqlident.QuoteIdent(dialect, c))
			}
			for _, row := range rows[1:] {
				vals := make([]string, 0, len(row))
				for _, v := range row {
					vals = append(vals, "'"+strings.ReplaceAll(v, "'", "''")+"'")
				}
				b.WriteString("INSERT INTO " + sqlident.QuoteQualified(dialect, n.entry.Schema, name) + " (" + strings.Join(colNames, ", ") + ") VALUES (" + strings.Join(vals, ", ") + ");\n")
			}
			d.runMaintenance(n, "导入 "+name, b.String(), true)
			d.setToast(fmt.Sprintf("已导入 %d 行到 %s", len(rows)-1, name))
		})
}

// exportSchemaDDL 从已加载的表节点生成 CREATE TABLE 脚本并保存。
func (d *nativeWindow) exportSchemaDDL(n *explorerNode) {
	s := d.app.currentSession()
	if s == nil {
		d.setToast("请先打开查询标签")
		return
	}
	dialect := d.nodeDialect(n)
	var b strings.Builder
	count := 0
	for _, node := range s.explorer.nodes {
		if node.entry.Kind != browse.ExplorerTable {
			continue
		}
		if n.asset != "" && node.asset != n.asset {
			continue
		}
		if n.entry.Database != "" && node.entry.Database != n.entry.Database {
			continue
		}
		if n.entry.Schema != "" && node.entry.Schema != n.entry.Schema {
			continue
		}
		cols := []string{}
		for _, child := range node.children {
			cn := s.explorer.nodes[child]
			if cn == nil || cn.entry.Kind != browse.ExplorerColumn {
				continue
			}
			typ := strings.TrimSpace(cn.entry.Detail)
			if typ == "" {
				typ = "TEXT"
			}
			cols = append(cols, "  "+sqlident.QuoteIdent(dialect, cn.entry.Name)+" "+typ)
		}
		if len(cols) == 0 {
			cols = append(cols, "  "+sqlident.QuoteIdent(dialect, "id")+" BIGINT")
		}
		b.WriteString("CREATE TABLE " + sqlident.QuoteQualified(dialect, node.entry.Schema, node.entry.Name) + " (\n" + strings.Join(cols, ",\n") + "\n);\n\n")
		count++
	}
	if count == 0 {
		d.setToast("当前分支没有可导出的表（请先展开表节点）")
		return
	}
	path := d.saveFileDialog("导出表结构", "schema-"+time.Now().Format("20060102")+".sql")
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		d.setToast("导出失败：" + err.Error())
		return
	}
	d.setToast(fmt.Sprintf("已导出 %d 张表结构", count))
}

var _ = wapi.RECT{}

// currentDialect 当前标签/浏览上下文方言。
func (d *nativeWindow) currentDialect() string {
	assetID := d.explorerCtx.ConnID
	if s := d.app.currentSession(); s != nil && s.assetID != "" {
		assetID = s.assetID
	}
	dialect := sqlident.Postgres
	if a := d.app.assetFor(assetID); a != nil {
		dialect = sqlident.Normalize(a.driver)
	}
	return dialect
}

// exportDictionary 从已加载列节点导出数据字典（CSV/Markdown）。
func (d *nativeWindow) exportDictionary(n *explorerNode) {
	s := d.app.currentSession()
	if s == nil {
		d.setToast("请先打开查询标签")
		return
	}
	var rows []sqlident.DictionaryColumn
	for _, node := range s.explorer.nodes {
		if node.entry.Kind != browse.ExplorerColumn {
			continue
		}
		if n.asset != "" && node.asset != n.asset {
			continue
		}
		parent := s.explorer.nodes[node.parent]
		tableName := ""
		if parent != nil {
			tableName = parent.entry.Schema
			if tableName != "" {
				tableName += "."
			}
			tableName += parent.entry.Name
		}
		detail := strings.TrimSpace(node.entry.Detail)
		typ, comment := detail, ""
		if idx := strings.Index(detail, " · "); idx > 0 {
			typ, comment = detail[:idx], detail[idx+3:]
		}
		rows = append(rows, sqlident.DictionaryColumn{
			Table: tableName, Column: node.entry.Name, Type: typ, Nullable: "", Default: "", Comment: comment,
		})
	}
	if len(rows) == 0 {
		d.setToast("请先展开表节点以加载列信息")
		return
	}
	path := d.saveFileDialog("导出数据字典", "数据字典.csv")
	if path == "" {
		return
	}
	var body string
	if strings.HasSuffix(strings.ToLower(path), ".md") {
		body = sqlident.FormatDictionaryMarkdown(rows)
	} else {
		body = sqlident.FormatDictionaryCSV(rows)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		d.setToast("导出失败：" + err.Error())
		return
	}
	d.setToast(fmt.Sprintf("已导出数据字典（%d 列）", len(rows)))
}

func writeStreamingXLSX(path string, res *resultSnapshot, view viewState) error {
	if res == nil {
		return fmt.Errorf("没有可导出的结果")
	}
	header := make([]string, 0, len(res.columns))
	for _, col := range res.columns {
		header = append(header, col.label)
	}
	order := visibleRowOrder(res, view)
	return datatransfer.WriteXLSXStream(path, "Result", header, func(emit func([]string) error) error {
		for _, idx := range order {
			row := make([]string, 0, len(res.columns))
			for _, col := range res.columns {
				row = append(row, resultCellTextStatic(res, idx, col.key))
			}
			if err := emit(row); err != nil {
				return err
			}
		}
		return nil
	})
}

// importData 支持 CSV 与 XLSX 的导入（自动编码/分隔符、类型推断、完整行）。
func (d *nativeWindow) importData(n *explorerNode) {
	path := wutil.OpenFile(int(d.hwnd), []string{"表格文件(*.csv,*.tsv,*.txt,*.xlsx)", "*.csv;*.tsv;*.txt;*.xlsx", "所有文件(*.*)", "*.*"}, "")
	if path == "" {
		return
	}
	dialect := d.nodeDialect(n)
	var headers []string
	var rows [][]string
	if strings.HasSuffix(strings.ToLower(path), ".xlsx") {
		sheets, err := datatransfer.XLSXSheets(path)
		if err != nil || len(sheets) == 0 {
			d.setToast("读取 Excel 工作表失败")
			return
		}
		header, err := datatransfer.StreamXLSX(path, sheets[0].Name, func(row []string, line int) error {
			rows = append(rows, append([]string(nil), row...))
			return nil
		})
		if err != nil {
			d.setToast("解析 Excel 失败：" + err.Error())
			return
		}
		headers = header
	} else {
		h, preview, _, _, err := datatransfer.ImportCSVFile(path)
		if err != nil || len(h) == 0 {
			d.setToast("解析 CSV 失败")
			return
		}
		headers = h
		rows = append(rows, preview...)
		// 读取完整文件（预览只含前 50 行）。
		f, ferr := os.Open(path)
		if ferr == nil {
			decoded := make([]byte, 0)
			if data, rerr := os.ReadFile(path); rerr == nil {
				text, _ := datatransfer.DecodeBytes(data)
				decoded = []byte(text)
			}
			_ = decoded
			rows = rows[:0]
			delim := datatransfer.DetectDelimiter(strings.Join(headers, ","))
			if data, rerr := os.ReadFile(path); rerr == nil {
				text, _ := datatransfer.DecodeBytes(data)
				delim = datatransfer.DetectDelimiter(text)
				datatransfer.StreamCSV(strings.NewReader(text), delim, true, func(row []string, line int) error {
					rows = append(rows, append([]string(nil), row...))
					return nil
				})
			}
			f.Close()
		}
	}
	if len(headers) == 0 {
		d.setToast("未识别到表头")
		return
	}
	types := make([]string, len(headers))
	for i := range headers {
		vals := make([]string, 0, min(len(rows), 500))
		for _, row := range rows[:min(len(rows), 500)] {
			if i < len(row) {
				vals = append(vals, row[i])
			}
		}
		types[i] = datatransfer.ColumnSQLType(dialect, datatransfer.InferColumnType(vals), 64)
	}
	defaultTable := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	ddl := func(name string) string {
		defs := make([]string, 0, len(headers))
		for i, h := range headers {
			defs = append(defs, "  "+sqlident.QuoteIdent(dialect, h)+" "+types[i])
		}
		return "CREATE TABLE " + sqlident.QuoteQualified(dialect, n.entry.Schema, name) + " (\n" + strings.Join(defs, ",\n") + "\n);\n"
	}
	d.showModal(modalInput, "导入数据", fmt.Sprintf("%s → %s（%d 行）", filepath.Base(path), d.nodeContextLabel(n), len(rows)),
		defaultTable, "导入前清空目标表？", false, ddl(defaultTable), "", "开始导入", func(value string, clear bool) {
			name := strings.TrimSpace(value)
			if name == "" {
				d.setToast("请输入目标表名")
				return
			}
			var b strings.Builder
			b.WriteString(ddl(name))
			if clear {
				b.WriteString("\n-- 注意：已勾选“导入前清空目标表”\nTRUNCATE TABLE " + sqlident.QuoteQualified(dialect, n.entry.Schema, name) + ";\n")
			}
			for _, stmt := range datatransfer.BuildInsertBatches(dialect, n.entry.Schema, name, headers, rows, datatransfer.BatchRowsForParams(len(headers), dialect, 500)) {
				b.WriteString(stmt)
			}
			d.runMaintenance(n, "导入 "+name, b.String(), true)
			d.setToast(fmt.Sprintf("已提交导入 %d 行到 %s", len(rows), name))
		})
}
