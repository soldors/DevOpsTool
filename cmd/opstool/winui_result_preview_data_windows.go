package main

// P32 SQL 结果只读表格预览 · 数据源适配、稳定键、比较与限额流式 TSV 构建。
// 本文件不持有窗口句柄，也不做任何后台并发读取；所有调用均在 UI 线程。

import (
	"errors"
	"fmt"
	"strings"

	"github.com/soldors/winui/widget"
	coreview "opstool/internal/core/result"
)

const (
	// p32CopyMaxCells 是单次复制选区允许的最大单元格数（数据格，不含额外表头）。
	p32CopyMaxCells = 4096
	// p32CopyMaxBytes 是单次复制允许的最大 UTF-8 字节数（4 MiB）。
	p32CopyMaxBytes = 4 << 20
)

var (
	errP32CopyNoSelection = errors.New("请先框选要复制的单元格区域")
	errP32CopyStaleSel    = errors.New("当前选区已不在可见行或可见列中，请重新框选")
	errP32CopyLimitCells  = errors.New("选区超过 4,096 格上限")
	errP32CopyLimitBytes  = errors.New("选区文本超过 4 MiB UTF-8 上限")
)

// p32SavedLayout 是挂在 resultSnapshot 上的唯一私有 UI 布局状态。
// 只保存列顺序/逻辑列宽/隐藏/冻结等布局字段，不保存筛选词、排序或行数据，
// 不参与 dataKey/revision 计算和任何持久化路径。
type p32SavedLayout struct {
	layout widget.TableLayout
}

// p32RowKeyOf 行键 = 原快照源行号加一（显式转 uint64 后再加，键 0 无效）。
func p32RowKeyOf(sourceRow int) uint64 {
	if sourceRow < 0 {
		return 0
	}
	return uint64(sourceRow) + 1
}

// p32ColKeyOf 列键 = 原快照列序号加一（显式转 uint64 后再加，键 0 无效）。
func p32ColKeyOf(sourceCol int) uint64 {
	if sourceCol < 0 {
		return 0
	}
	return uint64(sourceCol) + 1
}

// p32RowProvider 以源行下标提供惰性读取与原类型/数值比较。
// 真实结果走 cellOriginal（保留 NULL 标记、空串、原值区分）；测试惰性源按需生成。
type p32RowProvider struct {
	rowCount int
	colCount int
	readCell func(row, col int) (text string, isNull bool)
	compare  func(a, b, col int) int
}

func newP32SnapshotProvider(res *resultSnapshot) *p32RowProvider {
	if res == nil {
		return &p32RowProvider{}
	}
	p := &p32RowProvider{rowCount: res.rowCount(), colCount: len(res.columns)}
	p.readCell = func(row, col int) (string, bool) {
		if res == nil || col < 0 || col >= len(res.columns) || row < 0 || row >= res.rowCount() {
			return "", false
		}
		return cellOriginal(res, row, res.columns[col].key)
	}
	rawRows := res.raw != nil && res.rows == nil
	p.compare = func(a, b, col int) int {
		if col < 0 || col >= len(res.columns) {
			return 0
		}
		if rawRows {
			if a < 0 || b < 0 || a >= len(res.raw.Rows) || b >= len(res.raw.Rows) ||
				col >= len(res.raw.Rows[a]) || col >= len(res.raw.Rows[b]) {
				return 0
			}
			tn := ""
			if col < len(res.raw.Columns) {
				tn = res.raw.Columns[col].TypeName
			}
			return coreview.CompareCells(res.raw.Rows[a][col], res.raw.Rows[b][col], tn)
		}
		if a < 0 || b < 0 || a >= len(res.rows) || b >= len(res.rows) {
			return 0
		}
		rc := res.columns[col]
		if rc.typ == colNumber {
			return coreview.CompareCells(displayNumericCell(res, a, rc.key), displayNumericCell(res, b, rc.key), "numeric")
		}
		return strings.Compare(res.rows[a][rc.key], res.rows[b][rc.key])
	}
	return p
}

// p32BaseRows 把源行下标包装成 widget.TableRows；键为稳定非零行列键，与显示顺序无关。
type p32BaseRows struct {
	provider  *p32RowProvider
	colToSrc  map[uint64]int
	cellReads int // UI 线程纯计数：验证视口外无 CellText 读取，非原子、无跨线程使用
	keyReads  int // UI 线程纯计数：RowKey 调用次数
}

func (s *p32BaseRows) RowKey(index int) uint64 {
	if s == nil {
		return 0
	}
	s.keyReads++
	if s.provider == nil || index < 0 || index >= s.provider.rowCount {
		return 0
	}
	return p32RowKeyOf(index)
}

func (s *p32BaseRows) CellText(index int, column uint64) string {
	if s == nil || s.provider == nil {
		return ""
	}
	s.cellReads++
	col, ok := s.colToSrc[column]
	if !ok {
		return ""
	}
	text, _ := s.provider.readCell(index, col)
	return text
}

func p32NewBaseRows(provider *p32RowProvider) *p32BaseRows {
	colN := 0
	if provider != nil {
		colN = provider.colCount
	}
	s := &p32BaseRows{provider: provider, colToSrc: make(map[uint64]int, max(0, colN))}
	if provider != nil {
		for c := 0; c < provider.colCount; c++ {
			k := p32ColKeyOf(c)
			if k == 0 {
				continue
			}
			s.colToSrc[k] = c
		}
	}
	return s
}

// p32BuildSortCompare 构造仅在显式排序重建时使用的稳定比较函数（源行下标 a、b）。
func p32BuildSortCompare(provider *p32RowProvider, srcCol int, asc bool) func(a, b int) int {
	if provider == nil || provider.compare == nil || srcCol < 0 || srcCol >= provider.colCount {
		return nil
	}
	baseCmp := provider.compare
	return func(a, b int) int {
		r := baseCmp(a, b, srcCol)
		if asc {
			return r
		}
		return -r
	}
}

// p32MainFilterKeep 复现原网格全体匹配口径（跨页所有已加载匹配行），只读扫描发生在
// 显式重建时，绝不在 Draw 中执行。返回 nil 时 TableView 走零分配 identity 路径。
func p32MainFilterKeep(provider *p32RowProvider, lowerQuery string) func(index int) bool {
	if provider == nil || provider.readCell == nil || lowerQuery == "" {
		return nil
	}
	cols := provider.colCount
	read := provider.readCell
	return func(index int) bool {
		if index < 0 || index >= provider.rowCount {
			return false
		}
		for c := 0; c < cols; c++ {
			text, _ := read(index, c)
			if strings.Contains(strings.ToLower(text), lowerQuery) {
				return true
			}
		}
		return false
	}
}

// p32CopyWriter 是限额 io.Writer：写前按 int64 预检，绝不写入超出限额的字节。
type p32CopyWriter struct {
	b     strings.Builder
	limit int64
}

func (w *p32CopyWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.limit-int64(w.b.Len()) {
		return 0, errP32CopyLimitBytes
	}
	return w.b.Write(p)
}

// p32BuildSelectionTSV 通过 CellSelection 流式写出当前视图、当前非隐藏列顺序的选区 TSV。
// 386 安全算术提前拦截超大矩形；任何超限或写出失败均返回空字符串和错误，绝不产生部分文本。
func p32BuildSelectionTSV(sel *widget.CellSelection, src widget.TableRows, total int, cols []widget.Column) (string, int, int, error) {
	if sel == nil || !sel.Active() {
		return "", 0, 0, errP32CopyNoSelection
	}
	if src == nil || total <= 0 || len(cols) == 0 {
		return "", 0, 0, errP32CopyNoSelection
	}
	if !sel.Revalidate(src, total, cols) {
		return "", 0, 0, errP32CopyStaleSel
	}
	rows, ncols := sel.Size(cols)
	r64, c64 := int64(rows), int64(ncols)
	if r64 <= 0 || c64 <= 0 {
		return "", rows, ncols, errP32CopyNoSelection
	}
	// 用除法预检替代直接乘法，32 位下亦不会溢出，且在调用 Write/CellText 之前完成。
	if r64 > int64(p32CopyMaxCells) || c64 > int64(p32CopyMaxCells) || r64 > int64(p32CopyMaxCells)/c64 {
		return "", rows, ncols, fmt.Errorf("%w（当前 %d 行 × %d 列）", errP32CopyLimitCells, rows, ncols)
	}
	w := &p32CopyWriter{limit: int64(p32CopyMaxBytes)}
	// header=false：输出的恰好是选区矩形的数据格，格数与上面的 rows×ncols 一致。
	if err := sel.Write(w, src, total, cols, widget.ExportTSV, false); err != nil {
		if errors.Is(err, errP32CopyLimitBytes) {
			return "", rows, ncols, errP32CopyLimitBytes
		}
		return "", rows, ncols, fmt.Errorf("生成选区 TSV 失败: %w", err)
	}
	return w.b.String(), rows, ncols, nil
}
