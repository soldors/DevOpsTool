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
	"opstool/internal/core/sqlident"
)

func (d *nativeWindow) openSqlFile() {
	path := wutil.OpenFile(int(d.hwnd), []string{"SQL 文件(*.sql)", "*.sql", "所有文件(*.*)", "*.*"}, "")
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		d.setToast("读取 SQL 文件失败")
		return
	}
	ctx := d.explorerCtx
	d.newExplorerQuery(ctx.ConnID, ctx.Database, filepath.Base(path), string(data))
	d.runCurrent()
	d.setToast("已运行 SQL 文件 " + filepath.Base(path))
}

func (d *nativeWindow) catalogSQL(n *explorerNode, kind string) string {
	dialect := d.nodeDialect(n)
	switch dialect {
	case sqlident.MSSQL:
		switch kind {
		case "server-status":
			return "SELECT cpu_count, physical_memory_kb/1024 AS memory_mb, sqlserver_start_time FROM sys.dm_os_sys_info;"
		case "process-list":
			return "SELECT session_id, status, command, cpu_time, total_elapsed_time, wait_type FROM sys.dm_exec_requests;"
		case "tablespace":
			return `SELECT TOP (50) OBJECT_SCHEMA_NAME(p.object_id) AS schema_name, OBJECT_NAME(p.object_id) AS table_name,
       SUM(p.used_page_count)*8/1024.0 AS size_mb
FROM sys.dm_db_partition_stats p
GROUP BY p.object_id ORDER BY size_mb DESC;`
		case "dependencies":
			return `SELECT OBJECT_NAME(referencing_id) AS object_name, referenced_entity_name
FROM sys.sql_expression_dependencies ORDER BY object_name;`
		}
	case sqlident.MySQL:
		switch kind {
		case "server-status":
			return "SHOW STATUS;"
		case "process-list":
			return "SHOW PROCESSLIST;"
		case "tablespace":
			return `SELECT table_schema, table_name, ROUND((data_length+index_length)/1024/1024,2) AS size_mb
FROM information_schema.tables ORDER BY size_mb DESC LIMIT 50;`
		case "dependencies":
			return `SELECT table_schema, table_name, constraint_name, referenced_table_name
FROM information_schema.referential_constraints;`
		}
	case sqlident.Oracle:
		switch kind {
		case "server-status":
			return "SELECT * FROM v$instance;"
		case "process-list":
			return "SELECT sid, serial#, status, username, program FROM v$session;"
		case "tablespace":
			return `SELECT owner, segment_name, ROUND(bytes/1024/1024,2) AS size_mb FROM dba_segments ORDER BY bytes DESC FETCH FIRST 50 ROWS ONLY;`
		case "dependencies":
			return "SELECT owner, name, referenced_name, referenced_type FROM all_dependencies;"
		}
	default: // PostgreSQL
		switch kind {
		case "server-status":
			return "SELECT version(), current_database(), pg_size_pretty(pg_database_size(current_database())) AS db_size;"
		case "process-list":
			return "SELECT pid, state, query, wait_event_type, now()-query_start AS duration FROM pg_stat_activity WHERE state <> 'idle' ORDER BY query_start;"
		case "tablespace":
			return `SELECT schemaname, relname AS table_name,
       pg_size_pretty(pg_total_relation_size(relid)) AS total_size,
       pg_total_relation_size(relid) AS bytes
FROM pg_catalog.pg_statio_user_tables ORDER BY bytes DESC LIMIT 50;`
		case "dependencies":
			return `SELECT DISTINCT dependent.relname AS object_name, referenced.relname AS referenced_name
FROM pg_depend d
JOIN pg_class dependent ON dependent.oid = d.objid
JOIN pg_class referenced ON referenced.oid = d.refobjid
ORDER BY object_name;`
		}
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
	sqlFor := func(keyword string) string {
		kw := strings.ReplaceAll(keyword, "'", "''")
		switch dialect {
		case sqlident.MSSQL:
			return fmt.Sprintf("SELECT OBJECT_NAME(c.object_id) AS object_name, c.name AS column_name, t.name AS type_name FROM sys.columns c JOIN sys.types t ON t.user_type_id=c.user_type_id WHERE c.name LIKE N'%%%s%%';", kw)
		case sqlident.MySQL:
			return fmt.Sprintf("SELECT table_schema, table_name, column_name, data_type FROM information_schema.columns WHERE column_name LIKE '%%%s%%';", kw)
		case sqlident.Oracle:
			return fmt.Sprintf("SELECT owner, table_name, column_name, data_type FROM all_tab_columns WHERE column_name LIKE '%%%s%%';", kw)
		default:
			return fmt.Sprintf("SELECT table_schema, table_name, column_name, data_type FROM information_schema.columns WHERE column_name ILIKE '%%%s%%';", kw)
		}
	}
	d.showModal(modalInput, "全局搜索列名", "在 "+d.nodeContextLabel(n)+" 中搜索", "", "", false, sqlFor("keyword"), "", "搜索", func(value string, _ bool) {
		kw := strings.TrimSpace(value)
		if kw == "" {
			d.setToast("请输入搜索关键字")
			return
		}
		d.runMaintenance(n, "搜索 "+kw, sqlFor(kw), true)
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
	if err := writeSimpleXLSX(path, s.result, s.view); err != nil {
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
