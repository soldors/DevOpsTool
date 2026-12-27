package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/atomicfile"
	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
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
}

func (o tableExportOptions) delim() rune {
	if o.CSVDelim == 0 {
		return ','
	}
	return o.CSVDelim
}

func (d *nativeWindow) exportTableWithOptions(n *explorerNode, opts tableExportOptions, path string, ctx context.Context, cancel context.CancelFunc) {
	d.exportEpoch++
	epoch := d.exportEpoch
	live := d.live
	if n == nil || live == nil || live.assets == nil || live.creds == nil || path == "" {
		cancel()
		d.closeModal()
		d.setToast("连接服务未就绪")
		return
	}
	rec, ok := live.assets.Get(core.AssetID(n.asset))
	if !ok {
		cancel()
		d.closeModal()
		d.setToast("连接不存在")
		return
	}
	target := rec.Target()
	target.ReadOnly = true
	entry := n.entry
	if entry.Database != "" {
		target.Database = entry.Database
	}
	dialect := sqlident.Normalize(string(target.Driver))
	qualified := sqlident.QuoteQualified(dialect, entry.Schema, entry.Name)
	base := "SELECT * FROM " + qualified
	where := strings.TrimSpace(opts.Where)
	if where != "" {
		base += " WHERE (" + where + ")"
		if err := sqltext.ValidateReadOnly(base); err != nil {
			cancel()
			d.closeModal()
			d.setToast("导出筛选必须是只读条件：" + err.Error())
			return
		}
	}
	if opts.Limit > 0 {
		switch dialect {
		case sqlident.MSSQL:
			base = strings.Replace(base, "SELECT ", fmt.Sprintf("SELECT TOP (%d) ", opts.Limit), 1)
		case sqlident.Oracle:
			base = "SELECT * FROM (" + base + ") WHERE ROWNUM <= " + fmt.Sprint(opts.Limit)
		default:
			base += fmt.Sprintf(" LIMIT %d", opts.Limit)
		}
	}
	active := func() bool {
		return d.exportEpoch == epoch && d.modal.open && d.modal.kind == modalExport && d.modal.exportBusy
	}
	d.setToast("正在导出 " + entry.Name + " …")
	go func() {
		defer cancel()
		secrets, err := live.creds.Resolve(ctx, target.CredentialRef)
		count, size := 0, int64(0)
		if err == nil {
			readHeader := func() ([]string, error) {
				return streamRelationHeader(ctx, target, secrets, qualified)
			}
			progress := 0
			stream := func(fn func([]string, core.Row) error) (int, error) {
				onRow := func(cols []string, row core.Row) error {
					progress++
					if progress%200 == 0 {
						count := progress
						d.postToUI(func() {
							if active() {
								d.modal.exportDone = count
								invalidatePopup(d.modal.hwnd, nil)
							}
						})
					}
					return fn(cols, row)
				}
				if target.Driver == core.DriverMSSQL {
					return mssql.New().StreamQueryWithHeader(ctx, target, secrets, base, nil, onRow)
				}
				if target.Driver == core.DriverMySQL {
					return mysql.New().StreamQueryWithHeader(ctx, target, secrets, base, nil, onRow)
				}
				if target.Driver == core.DriverOracle {
					return oracle.New().StreamQueryWithHeader(ctx, target, secrets, base, nil, onRow)
				}
				return postgres.New().StreamQueryWithHeader(ctx, target, secrets, base, nil, onRow)
			}
			count, err = writeRelationExport(ctx, path, entry, opts, dialect, readHeader, stream)
		}
		if st, e := os.Stat(path); e == nil && err == nil {
			size = st.Size()
		}
		canceled := ctx.Err() == context.Canceled
		d.postToUI(func() {
			if d.exportEpoch != epoch || !d.modal.open || d.modal.kind != modalExport {
				return
			}
			if active() {
				d.closeModal()
			}
			if err != nil {
				if canceled {
					d.setToast("导出已取消")
				} else {
					d.setToast("导出失败：" + err.Error())
				}
				return
			}
			d.showFolderConfirm(path, fmt.Sprintf("已导出 %d 行到 %s（%.1f KB）", count, filepath.Base(path), float64(size)/1024))
		})
	}()
}

func writeRelationExport(ctx context.Context, path string, entry browse.ExplorerEntry, opts tableExportOptions, dialect string,
	readHeader func() ([]string, error), stream func(func([]string, core.Row) error) (int, error)) (int, error) {
	header, err := readHeader()
	if err != nil {
		return 0, err
	}
	readRows := stream
	stream = func(fn func([]string, core.Row) error) (int, error) {
		return readRows(func(columns []string, row core.Row) error {
			if len(row) != len(header) || !slices.Equal(columns, header) {
				return fmt.Errorf("导出列与最初读取的结构不一致，请刷新后重试")
			}
			return fn(columns, row)
		})
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".opstool-export-*.tmp")
	if err != nil {
		return 0, err
	}
	tempPath := file.Name()
	defer os.Remove(tempPath)
	var count int
	if opts.Format == "xlsx" {
		if err := file.Close(); err != nil {
			return 0, err
		}
		sheet := firstNonEmpty(strings.TrimSpace(opts.SheetName), entry.Name)
		err = datatransfer.WriteXLSXStream(tempPath, sheet, header, func(emit func([]string) error) error {
			var streamErr error
			count, streamErr = stream(func(_ []string, row core.Row) error {
				values := make([]string, len(row))
				for i, cell := range row {
					values[i] = cell.Text
				}
				return emit(values)
			})
			return streamErr
		})
	} else {
		count, err = writeRelationExportRows(file, entry, opts, dialect, header, stream)
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := atomicfile.Replace(tempPath, path); err != nil {
		return 0, err
	}
	return count, nil
}

func writeRelationExportRows(file *os.File, entry browse.ExplorerEntry, opts tableExportOptions, dialect string,
	header []string, stream func(func([]string, core.Row) error) (int, error)) (int, error) {
	if opts.Format == "csv" {
		w := datatransfer.NewCSVWriter(file, opts.delim(), opts.CSVBOM)
		if err := w.WriteRow(header); err != nil {
			return 0, err
		}
		count, err := stream(func(_ []string, row core.Row) error {
			values := make([]string, len(row))
			for i, cell := range row {
				values[i] = cell.Text
				if opts.CSVNull && cell.Value == nil {
					values[i] = "NULL"
				}
			}
			return w.WriteRow(values)
		})
		if err == nil {
			err = w.Flush()
		}
		return count, err
	}
	if opts.Format == "json" {
		columns, err := json.Marshal(header)
		if err != nil {
			return 0, err
		}
		if _, err := fmt.Fprintf(file, "{\"columns\":%s,\"rows\":[", columns); err != nil {
			return 0, err
		}
		first := true
		enc := json.NewEncoder(file)
		count, err := stream(func(_ []string, row core.Row) error {
			values := make([]any, len(row))
			for i, cell := range row {
				if cell.Value != nil {
					values[i] = cell.Text
				}
			}
			if !first {
				if _, err := file.WriteString(","); err != nil {
					return err
				}
			}
			first = false
			return enc.Encode(values)
		})
		if err == nil {
			_, err = file.WriteString("]}\n")
		}
		return count, err
	}
	if opts.Format != "insert" || entry.Kind == browse.ExplorerView {
		return 0, fmt.Errorf("不支持的导出格式")
	}
	insertDialect := firstNonEmpty(opts.InsertDialect, dialect)
	batch := opts.InsertBatch
	if batch < 1 {
		batch = 100
	}
	batch = datatransfer.BatchRowsForParams(len(header), insertDialect, batch)
	buf := make([]core.Row, 0, batch)
	flush := func() error {
		for _, stmt := range datatransfer.BuildInsertCellBatches(insertDialect, entry.Schema, entry.Name, header, buf, batch) {
			if _, err := file.WriteString(stmt); err != nil {
				return err
			}
		}
		buf = buf[:0]
		return nil
	}
	count, err := stream(func(_ []string, row core.Row) error {
		buf = append(buf, row)
		if len(buf) >= batch {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	return count, err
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
	wapi.SendMessageW(m.edit, 0x000C, 0, 0)
}

// paintExportDialog 绘制导出配置。
func (d *nativeWindow) paintExportDialog(dc uintptr, r wapi.RECT, p nativePainter, pal wsPalette, px func(int32) int32) {
	m := &d.modal
	p.textLeft(dc, box(px(24), px(16), r.Right-px(48), px(24)), p.panelTitle, pal.Text, "导出数据")
	p.textLeft(dc, box(px(24), px(48), r.Right-px(48), px(20)), p.status, pal.Text3, m.subtitle)
	m.searchRects = m.searchRects[:0]
	// 格式胶囊
	formats := []struct{ key, label string }{{"csv", "CSV"}, {"xlsx", "Excel (.xlsx)"}, {"json", "JSON"}}
	if m.exportNode.entry.Kind != browse.ExplorerView {
		formats = append(formats, struct{ key, label string }{"insert", "INSERT SQL"})
	}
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
	if m.exportBusy {
		p.textLeft(dc, box(px(24), px(154), r.Right-px(48), px(28)), p.status, pal.Text, fmt.Sprintf("正在导出，已读取 %d 行", m.exportDone))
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
	} else if m.exportFormat == "insert" {
		row("目标方言：" + strings.ToUpper(m.exportDialect))
		row(fmt.Sprintf("每批合并行数：%d", m.exportBatch))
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
	p.textCenter(dc, m.okRect, p.bodyStrong, themeWhite, "开始导出")
}

// handleExportDialogClick 处理导出弹窗点击。
func (d *nativeWindow) handleExportDialogClick(x, y int32) {
	m := &d.modal
	if inside(m.noRect, x, y) {
		if m.exportBusy {
			if m.onCancel != nil {
				m.onCancel()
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
	if m.exportBusy {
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
	formatCount := 4
	if m.exportNode.entry.Kind == browse.ExplorerView {
		formatCount = 3
	}
	if idx < formatCount {
		switch idx {
		case 0:
			m.exportFormat = "csv"
		case 1:
			m.exportFormat = "xlsx"
		case 2:
			m.exportFormat = "json"
		case 3:
			m.exportFormat = "insert"
		}
		invalidatePopup(m.hwnd, nil)
		return
	}
	opt := idx - formatCount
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
	case "xlsx", "json":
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
		}
	}
	invalidatePopup(m.hwnd, nil)
}

// startExportDialog 选择路径并启动导出。
func (d *nativeWindow) startExportDialog() {
	m := d.modal
	if m.exportNode == nil || m.exportBusy || d.live == nil {
		return
	}
	ext := ".csv"
	switch m.exportFormat {
	case "xlsx":
		ext = ".xlsx"
	case "json":
		ext = ".json"
	case "insert":
		ext = ".sql"
	}
	where := strings.TrimSpace(d.modalValue())
	path := d.saveFileDialog("导出数据", m.exportNode.entry.Name+ext)
	if path == "" {
		return
	}
	ctx, cancel := context.WithCancel(d.live.ctx)
	opts := tableExportOptions{
		Format: m.exportFormat, Where: where, Limit: m.exportLimit,
		CSVBOM: m.exportBOM, CSVDelim: m.exportDelim, CSVNull: m.exportCSVNull,
		SheetName: m.exportNode.entry.Name, InsertDialect: m.exportDialect,
		InsertBatch: m.exportBatch,
	}
	m.exportBusy = true
	m.onCancel = cancel
	invalidatePopup(m.hwnd, nil)
	d.exportTableWithOptions(m.exportNode, opts, path, ctx, cancel)
}
