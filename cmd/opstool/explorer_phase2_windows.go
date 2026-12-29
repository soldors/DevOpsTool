package main

// explorer_phase2_windows.go · 运行 SQL 文件 / 目录查询 / 导入导出等运维入口。

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/soldors/winui/host"

	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

func (d *nativeWindow) openSqlFile(n *explorerNode) {
	path, _ := pickOpenFile(d.hwnd, host.FileDialog{Title: "打开文件", Filters: []host.FileFilter{
		{Name: "SQL 文件(*.sql)", Pattern: "*.sql"}, {Name: "所有文件(*.*)", Pattern: "*.*"},
	}})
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
	ctx := d.explorerSelectedNode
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
		if ns.batchRun != nil {
			d.setToast(fmt.Sprintf("已开始执行 %s（%s，%d 批）", filepath.Base(path), enc, len(batches)))
		}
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
			res := s.result.active()
			cols := make([]string, 0, len(res.columns))
			for _, col := range res.columns {
				cols = append(cols, sqlident.QuoteIdent(dialect, col.label))
			}
			var b strings.Builder
			order := visibleRowOrder(s.result.active(), s.view)
			values := make([]string, 0, len(cols))
			for _, idx := range order {
				values = values[:0]
				for _, col := range res.columns {
					v := d.resultCellText(res, idx, col.key)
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
	if err := writeStreamingXLSX(path, s.result.active(), s.view); err != nil {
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
	if res == nil || idx < 0 || idx >= res.rowCount() {
		return ""
	}
	return res.displayText(idx, key)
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
	d.setToast("请选择 CSV / Excel 文件")
	path, _ := pickOpenFile(d.hwnd, host.FileDialog{Title: "打开文件", Filters: []host.FileFilter{
		{Name: "表格文件(*.csv,*.tsv,*.txt,*.xlsx)", Pattern: "*.csv;*.tsv;*.txt;*.xlsx"}, {Name: "所有文件(*.*)", Pattern: "*.*"},
	}})
	if path == "" {
		return
	}
	var sheets []string
	sheet := ""
	if strings.HasSuffix(strings.ToLower(path), ".xlsx") {
		list, err := datatransfer.XLSXSheets(path)
		if err != nil || len(list) == 0 {
			d.setToast("读取 Excel 工作表失败")
			return
		}
		for _, s := range list {
			sheets = append(sheets, s.Name)
		}
		sheet = sheets[0]
	}
	headers, preview, delim, encoding, err := datatransfer.PreviewImport(path, sheet, 50)
	if err != nil {
		d.setToast("解析表格失败：" + err.Error())
		return
	}
	if len(headers) == 0 {
		d.setToast("未识别到表头")
		return
	}
	d.openImportWizard(n, path, headers, preview, sheets, delim, encoding, -1)
}
