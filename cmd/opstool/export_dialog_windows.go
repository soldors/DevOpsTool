package main

// export_dialog_windows.go · 表/视图导出配置弹窗（480px）。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

type tableExportOptions struct {
	Format        string
	Where         string
	Limit         int
	CSVBOM        bool
	CSVDelim      rune
	CSVNull       bool
	SheetName     string
	InsertDialect string
	InsertBatch   int
	IncludeDDL    bool
}

func (o tableExportOptions) delim() rune {
	if o.CSVDelim == 0 {
		return ','
	}
	return o.CSVDelim
}

// exportTableWithOptions 按配置流式导出（复制自 export_stream_windows.go，带选项）。
func (d *nativeWindow) exportTableWithOptions(n *explorerNode, opts tableExportOptions, path string, ctx context.Context) {
	if n == nil || d.live == nil || path == "" {
		return
	}
	rec, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		d.setToast("连接不存在")
		return
	}
	target := rec.Target()
	if n.entry.Database != "" {
		target.Database = n.entry.Database
	}
	dialect := sqlident.Normalize(string(target.Driver))
	qualified := sqlident.QuoteQualified(dialect, n.entry.Schema, n.entry.Name)
	base := "SELECT * FROM " + qualified
	where := strings.TrimSpace(opts.Where)
	if where != "" {
		base += " WHERE " + where
	}
	if opts.Limit > 0 {
		switch dialect {
		case sqlident.MSSQL:
			base = "SELECT TOP (" + fmt.Sprint(opts.Limit) + ") * FROM " + qualified
			if where != "" {
				base += " WHERE " + where
			}
		case sqlident.Oracle:
			base += " FETCH FIRST " + fmt.Sprint(opts.Limit) + " ROWS ONLY"
		default:
			base += " LIMIT " + fmt.Sprint(opts.Limit)
		}
	}
	secrets, err := d.live.creds.Resolve(context.Background(), rec.CredentialRef)
	if err != nil {
		d.setToast("无法读取连接凭据")
		return
	}
	d.setToast("正在导出 " + n.entry.Name + " …")
	go func() {
		defer func() { d.exportCancel = nil }()
		progress := func() {
			d.postToUI(func() {
				if d.modal.open && d.modal.kind == modalExport && d.modal.exportBusy {
					d.modal.exportDone++
					if d.modal.exportDone%200 == 0 {
						invalidatePopup(d.modal.hwnd, nil)
					}
				}
			})
		}
		openStream := func(fn func([]string, []string) error) (int, error) {
			wrapped := func(cols, row []string) error {
				progress()
				return fn(cols, row)
			}
			fn = wrapped
			if target.Driver == core.DriverMSSQL {
				a := mssql.New()
				defer a.Close()
				return a.StreamQuery(ctx, target, secrets, base, fn)
			}
			if target.Driver == core.DriverMySQL {
				return mysql.New().StreamQuery(ctx, target, secrets, base, fn)
			}
			if target.Driver == core.DriverOracle {
				return oracle.New().StreamQuery(ctx, target, secrets, base, fn)
			}
			a := postgres.New()
			defer func() { _ = a.Close(context.Background()) }()
			return a.StreamQuery(ctx, target, secrets, base, fn)
		}
		header, err := d.streamHeader(ctx, target, secrets, dialect, qualified, base)
		if err != nil {
			d.postToUI(func() { d.setToast("导出失败：" + err.Error()) })
			return
		}
		written, werr := 0, error(nil)
		switch opts.Format {
		case "csv":
			f, ferr := os.Create(path)
			if ferr != nil {
				werr = ferr
				break
			}
			w := datatransfer.NewCSVWriter(f, opts.delim(), opts.CSVBOM)
			first := true
			written, werr = openStream(func(cols []string, row []string) error {
				if first {
					first = false
					if err := w.WriteRow(cols); err != nil {
						return err
					}
				}
				if opts.CSVNull {
					for i, v := range row {
						if v == "" {
							row[i] = "NULL"
						}
					}
				}
				return w.WriteRow(row)
			})
			if werr == nil {
				werr = w.Flush()
			}
			f.Close()
		case "xlsx":
			sheet := opts.SheetName
			if strings.TrimSpace(sheet) == "" {
				sheet = n.entry.Name
			}
			werr = datatransfer.WriteXLSXStream(path, sheet, header, func(emit func([]string) error) error {
				_, err := openStream(func(_ []string, row []string) error { return emit(row) })
				return err
			})
		default: // insert
			insertDialect := opts.InsertDialect
			if insertDialect == "" {
				insertDialect = dialect
			}
			f, ferr := os.Create(path)
			if ferr != nil {
				werr = ferr
				break
			}
			if opts.IncludeDDL {
				defs := make([]string, 0, len(header))
				for _, h := range header {
					defs = append(defs, "  "+sqlident.QuoteIdent(insertDialect, h)+" TEXT")
				}
				fmt.Fprintf(f, "CREATE TABLE %s (\n%s\n);\nGO\n", sqlident.QuoteQualified(insertDialect, n.entry.Schema, n.entry.Name), strings.Join(defs, ",\n"))
			}
			batch := opts.InsertBatch
			if batch < 1 {
				batch = 100
			}
			buf := make([][]string, 0, batch)
			flush := func() error {
				for _, stmt := range datatransfer.BuildInsertBatches(insertDialect, n.entry.Schema, n.entry.Name, header, buf, datatransfer.BatchRowsForParams(len(header), insertDialect, batch)) {
					if _, err := f.WriteString(stmt); err != nil {
						return err
					}
				}
				buf = buf[:0]
				return nil
			}
			written, werr = openStream(func(_ []string, row []string) error {
				buf = append(buf, append([]string(nil), row...))
				if len(buf) >= batch {
					return flush()
				}
				return nil
			})
			if werr == nil {
				werr = flush()
			}
			f.Close()
		}
		size := int64(0)
		if st, err := os.Stat(path); err == nil {
			size = st.Size()
		}
		d.postToUI(func() {
			d.closeModal()
			if werr != nil {
				if ctx.Err() != nil {
					d.setToast("导出已取消")
					return
				}
				d.setToast("导出失败：" + werr.Error())
				return
			}
			if opts.Format == "xlsx" {
				_, _ = written, size
			}
			d.showFolderConfirm(path, fmt.Sprintf("已导出 %d 行到 %s（%.1f KB）", written, filepath.Base(path), float64(size)/1024))
		})
	}()
}

// openExportDialog 打开导出配置弹窗。
func (d *nativeWindow) openExportDialog(n *explorerNode, format string) {
	if n == nil {
		return
	}
	d.showModal(modalExport, "导出数据", d.nodeContextLabel(n)+" · "+n.entry.Name, "", "", false, "", "", "开始导出", nil)
	if !d.modal.open {
		return
	}
	m := &d.modal
	m.exportNode = n
	m.exportFormat = format
	m.exportLimit = 0
	m.exportBOM = true
	m.exportDelim = ','
	m.exportDialect = string(sqlident.Normalize(d.nodeDialect(n)))
	m.exportBatch = 100
	m.exportCSVNull = false
	m.exportDDL = false
	wapi.SendMessageW(m.edit, 0x000C, 0, 0)
}

// paintExportDialog 绘制导出配置。
func (d *nativeWindow) paintExportDialog(dc uintptr, r wapi.RECT, p nativePainter, pal wsPalette, px func(int32) int32) {
	m := &d.modal
	p.textLeft(dc, box(px(24), px(16), r.Right-px(48), px(24)), p.panelTitle, pal.Text, "导出数据")
	p.textLeft(dc, box(px(24), px(48), r.Right-px(48), px(20)), p.status, pal.Text3, m.subtitle)
	m.searchRects = m.searchRects[:0]
	// 格式胶囊
	formats := []struct{ key, label string }{{"csv", "CSV"}, {"xlsx", "Excel (.xlsx)"}, {"insert", "INSERT SQL"}}
	x := int32(px(24))
	for _, f := range formats {
		w := textWidth(dc, p.status, f.label) + px(22)
		chip := box(x, px(84), w, px(24))
		if m.exportFormat == f.key {
			aaFillRoundRect(dc, p, chip, px(12), pal.AccentSoft)
			p.textCenter(dc, chip, p.status, pal.Accent, f.label)
		} else {
			aaStrokeRoundRect(dc, p, chip, px(12), pal.Border, 1)
			p.textCenter(dc, chip, p.status, pal.Text3, f.label)
		}
		m.searchRects = append(m.searchRects, chip)
		x = chip.Right + px(8)
	}
	p.textLeft(dc, box(px(24), px(124), px(120), px(18)), p.status, pal.Text3, "WHERE 条件（可选）")
	// 行选项
	y := int32(px(188))
	row := func(label string) wapi.RECT {
		r := box(px(24), y, r.Right-px(48), px(24))
		p.textLeft(dc, r, p.body, pal.Text, label)
		m.searchRects = append(m.searchRects, r)
		y += px(28)
		return r
	}
	limitLabel := "行数限制：不限"
	if m.exportLimit > 0 {
		limitLabel = fmt.Sprintf("行数限制：%d", m.exportLimit)
	}
	row(limitLabel)
	if m.exportFormat == "csv" {
		bom := "UTF-8 BOM：开"
		if !m.exportBOM {
			bom = "UTF-8 BOM：关"
		}
		row(bom)
		row("分隔符：" + string(m.exportDelim))
		nullLabel := "NULL 表示：空串"
		if m.exportCSVNull {
			nullLabel = "NULL 表示：NULL"
		}
		row(nullLabel)
	} else if m.exportFormat == "xlsx" {
		row("工作表：" + m.exportNode.entry.Name)
		row("首行冻结加粗：是")
	} else {
		row("目标方言：" + strings.ToUpper(m.exportDialect))
		row(fmt.Sprintf("每批合并行数：%d", m.exportBatch))
		ddl := "生成前导 CREATE TABLE：关"
		if m.exportDDL {
			ddl = "生成前导 CREATE TABLE：开"
		}
		row(ddl)
	}
	p.textLeft(dc, box(px(24), r.Bottom-px(110), r.Right-px(48), px(40)), p.status, pal.Text3,
		"保存路径在点击开始后选择；导出在后台流式执行，可继续使用编辑器。")
	m.okRect = box(r.Right-px(24)-px(110), r.Bottom-px(52), px(110), px(32))
	m.noRect = box(m.okRect.Left-px(8)-px(78), r.Bottom-px(52), px(78), px(32))
	if m.hover == 0 {
		aaFillRoundRect(dc, p, m.noRect, px(6), pal.Surface2)
	}
	aaStrokeRoundRect(dc, p, m.noRect, px(6), pal.Border, 1)
	p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消")
	aaFillRoundRect(dc, p, m.okRect, px(6), pal.Accent)
	p.textCenter(dc, m.okRect, p.bodyStrong, rgb(255, 255, 255), "开始导出")
}

// handleExportDialogClick 处理导出弹窗点击。
func (d *nativeWindow) handleExportDialogClick(x, y int32) {
	m := &d.modal
	if inside(m.noRect, x, y) {
		if m.exportBusy {
			if d.exportCancel != nil {
				d.exportCancel()
			}
			d.closeModal()
			return
		}
		d.closeModal()
		return
	}
	if inside(m.okRect, x, y) {
		d.startExportDialog()
		return
	}
	idx := -1
	for i, rect := range m.searchRects {
		if inside(rect, x, y) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	// 前 3 个是格式胶囊。
	if idx < 3 {
		switch idx {
		case 0:
			m.exportFormat = "csv"
		case 1:
			m.exportFormat = "xlsx"
		case 2:
			m.exportFormat = "insert"
		}
		invalidatePopup(m.hwnd, nil)
		return
	}
	opt := idx - 3
	limitCycle := []int{0, 1000, 10000, 100000}
	switch m.exportFormat {
	case "csv":
		switch opt {
		case 0:
			for i, v := range limitCycle {
				if v == m.exportLimit {
					m.exportLimit = limitCycle[(i+1)%len(limitCycle)]
					break
				}
			}
		case 1:
			m.exportBOM = !m.exportBOM
		case 2:
			switch m.exportDelim {
			case ',':
				m.exportDelim = ';'
			case ';':
				m.exportDelim = '\t'
			default:
				m.exportDelim = ','
			}
		case 3:
			m.exportCSVNull = !m.exportCSVNull
		}
	case "xlsx":
		if opt == 0 {
			for i, v := range limitCycle {
				if v == m.exportLimit {
					m.exportLimit = limitCycle[(i+1)%len(limitCycle)]
					break
				}
			}
		}
	default:
		switch opt {
		case 0:
			for i, v := range limitCycle {
				if v == m.exportLimit {
					m.exportLimit = limitCycle[(i+1)%len(limitCycle)]
					break
				}
			}
		case 1:
			dialects := []string{"mssql", "postgres", "mysql", "oracle"}
			for i, v := range dialects {
				if v == m.exportDialect {
					m.exportDialect = dialects[(i+1)%len(dialects)]
					break
				}
			}
		case 2:
			switch m.exportBatch {
			case 100:
				m.exportBatch = 500
			case 500:
				m.exportBatch = 1000
			default:
				m.exportBatch = 100
			}
		case 3:
			m.exportDDL = !m.exportDDL
		}
	}
	invalidatePopup(m.hwnd, nil)
}

// startExportDialog 选择路径并启动导出。
func (d *nativeWindow) startExportDialog() {
	m := d.modal
	if m.exportNode == nil {
		return
	}
	ext := ".csv"
	switch m.exportFormat {
	case "xlsx":
		ext = ".xlsx"
	case "insert":
		ext = ".sql"
	}
	where := strings.TrimSpace(d.modalValue())
	path := d.saveFileDialog("导出数据", m.exportNode.entry.Name+ext)
	if path == "" {
		return
	}
	ctx, cancel := context.WithCancel(d.live.ctx)
	d.exportCancel = cancel
	opts := tableExportOptions{
		Format: m.exportFormat, Where: where, Limit: m.exportLimit,
		CSVBOM: m.exportBOM, CSVDelim: m.exportDelim, CSVNull: m.exportCSVNull,
		SheetName: m.exportNode.entry.Name, InsertDialect: m.exportDialect,
		InsertBatch: m.exportBatch, IncludeDDL: m.exportDDL,
	}
	m.exportBusy = true
	m.onCancel = d.exportCancel
	invalidatePopup(m.hwnd, nil)
	d.exportTableWithOptions(m.exportNode, opts, path, ctx)
}
