package uitest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/widget"
)

type p36OrderSource struct {
	rowKeyCalls int
	cellCalls   int
	swap01      bool
}

func (s *p36OrderSource) RowKey(i int) uint64 {
	s.rowKeyCalls++
	return uint64(s.baseIdx(i))*3 + 17
}

func (s *p36OrderSource) baseIdx(i int) int {
	if s.swap01 {
		if i == 0 {
			return 1
		}
		if i == 1 {
			return 0
		}
	}
	return i
}

func (s *p36OrderSource) CellText(i int, col uint64) string {
	s.cellCalls++
	return fmt.Sprintf("业务正文_CELL_BODY_%d_%d", s.baseIdx(i), col)
}

type p36TableViewImpl struct {
	table     widget.Table
	cols      []widget.Column
	src       *p36OrderSource
	total     int
	rect      gfx.Rect
	nodes     []host.AccessibilityTreeNode
	buildRK   int
	buildCC   int
	nilLabels bool
}

func (v *p36TableViewImpl) Draw(f *host.Frame) {
	b := f.Bounds
	f.Fill(b, f.Theme.PageCanvas)
	v.rect = gfx.Rect{Left: b.Left + 12, Top: b.Top + 8, Right: b.Right - 12, Bottom: b.Bottom - 12}
	v.table.Draw(f, 8800, 8801, v.rect, v.cols, v.total, v.src)
	rk0, cc0 := v.src.rowKeyCalls, v.src.cellCalls
	labels := widget.TableAccessibilityLabels{}
	if !v.nilLabels {
		labels = widget.TableAccessibilityLabels{
			RowName: func(viewRow int, rowKey uint64) string { return fmt.Sprintf("数据行-RK%d", rowKey) },
			CellName: func(viewRow int, colPos int, rowKey, colKey uint64) string {
				return fmt.Sprintf("单元格-RK%d-C%d", rowKey, colPos)
			},
		}
	}
	nodes := v.table.AccessibilityTreeNodes(8800, 0, "百万数据表", true, v.cols, v.total, labels)
	v.buildRK = v.src.rowKeyCalls - rk0
	v.buildCC = v.src.cellCalls - cc0
	v.nodes = nodes
}

func (v *p36TableViewImpl) Activate(*host.Window, host.WidgetID, host.CommandID) {}
func (v *p36TableViewImpl) AccessibilityContent() host.AccessibilityContent {
	return host.AccessibilityContent{WindowName: "P36 虚拟表格窗口", Enabled: true}
}
func (v *p36TableViewImpl) AccessibilityTree() host.AccessibilityTreeContent {
	return host.AccessibilityTreeContent{Enabled: true, Nodes: v.nodes}
}

type p36CellProbe struct {
	err                            error
	rows, cols                     int32
	propRows, propCols             int32
	getRow, getCol                 int32
	rowSpan, colSpan               int32
	propRow, propCol               int32
	containsGrid, contRTIDSame     bool
	cellRTID                       []int32
	outRowHR1, outRowHR2, outColHR int32
	offHR                          int32
	offIsNil                       bool
	offQueried                     bool
	subtreeNodes                   int
	headerMiss                     int
	hasCellBody                    bool
}

func p36ProbeGridOnClient(auto uintptr, hwnd uintptr, probeRow, probeCol, offRow int32, probeOff bool, headers []string) p36CellProbe {
	p := p36CellProbe{}
	rootElem, hr := win32.UIAClientElementFromHandle(auto, hwnd)
	if hr < 0 || rootElem == 0 {
		p.err = p36Err("EFH hr=0x%x", uint32(hr))
		return p
	}
	defer win32.UIAClientRelease(rootElem)
	walker, whr := win32.UIAClientGetTreeWalker(auto, 0)
	if whr < 0 || walker == 0 {
		p.err = p36Err("walker failed")
		return p
	}
	defer win32.UIAClientRelease(walker)
	tableEl, tErr := p36WalkerChildByName(walker, rootElem, "百万数据表")
	if tErr != nil || tableEl == 0 {
		p.err = p36Err("table node not found")
		return p
	}
	defer win32.UIAClientRelease(tableEl)

	names, _, _ := p36WalkerCollectAll(walker, tableEl, 4096)
	p.subtreeNodes = len(names) + 1 // include table root element itself (matches len(view tree nodes))
	hset := make(map[string]bool, len(headers))
	for _, h := range headers {
		hset[h] = true
	}
	for _, nm := range names {
		if hset[nm] {
			delete(hset, nm)
		}
		if strings.Contains(nm, "CELL_BODY") {
			p.hasCellBody = true
		}
	}
	p.headerMiss = len(hset)

	giid := win32.UIAIIDClientGridPattern()
	gridPat, hp := win32.UIAClientGetCurrentPatternAs(tableEl, win32.UIAPatternGrid, &giid)
	if hp < 0 || gridPat == 0 {
		p.err = p36Err("Grid pattern hr=0x%x", uint32(hp))
		return p
	}
	defer win32.UIAClientRelease(gridPat)
	var hrC int32
	p.rows, p.cols, hrC = win32.UIAClientGridCounts(gridPat)
	if hrC < 0 {
		p.err = p36Err("GridCounts failed")
		return p
	}
	_, rv, hr1 := win32.UIAClientProperty(tableEl, win32.UIAPropertyGridRowCount)
	_, cv, hr2 := win32.UIAClientProperty(tableEl, win32.UIAPropertyGridColumnCount)
	if hr1 < 0 || hr2 < 0 {
		p.err = p36Err("Grid props failed")
		return p
	}
	p.propRows, p.propCols = int32(uint32(rv)), int32(uint32(cv))

	cellEl, hItem := win32.UIAClientGridGetItem(gridPat, probeRow, probeCol)
	if hItem < 0 || cellEl == 0 {
		p.err = p36Err("GetItem(%d,%d) hr=0x%x", probeRow, probeCol, uint32(hItem))
		return p
	}
	defer win32.UIAClientRelease(cellEl)
	sa, hrSA := win32.UIAClientGetRuntimeID(cellEl)
	if hrSA >= 0 && sa != 0 {
		vals, _, _ := win32.SafeArrayI4Values(sa)
		p.cellRTID = vals
		win32.SafeArrayDestroyHandle(sa)
	}
	iiid := win32.UIAIIDClientGridItemPattern()
	itemPat, hIP := win32.UIAClientGetCurrentPatternAs(cellEl, win32.UIAPatternGridItem, &iiid)
	if hIP < 0 || itemPat == 0 {
		p.err = p36Err("GridItem pattern hr=0x%x", uint32(hIP))
		return p
	}
	defer win32.UIAClientRelease(itemPat)
	p.getRow, p.getCol, p.rowSpan, p.colSpan, _ = win32.UIAClientGridItemCoords(itemPat)
	_, rpv, _ := win32.UIAClientProperty(cellEl, win32.UIAPropertyGridItemRow)
	_, cpv, _ := win32.UIAClientProperty(cellEl, win32.UIAPropertyGridItemColumn)
	p.propRow, p.propCol = int32(uint32(rpv)), int32(uint32(cpv))

	contEl, hc := win32.UIAClientGridItemContainingGrid(itemPat)
	if hc >= 0 && contEl != 0 {
		p.containsGrid, _ = win32.UIAClientCompareElements(auto, contEl, tableEl)
		saG1, hrS1 := win32.UIAClientGetRuntimeID(tableEl)
		saG2, hrS2 := win32.UIAClientGetRuntimeID(contEl)
		if hrS1 >= 0 && hrS2 >= 0 && saG1 != 0 && saG2 != 0 {
			p.contRTIDSame, _ = win32.UIAClientCompareRuntimeIDs(auto, saG1, saG2)
		}
		win32.SafeArrayDestroyHandle(saG1)
		win32.SafeArrayDestroyHandle(saG2)
		win32.UIAClientRelease(contEl)
	}

	b1, hrO1 := win32.UIAClientGridGetItem(gridPat, -1, 0)
	if b1 != 0 {
		win32.UIAClientRelease(b1)
	}
	b2, hrO2 := win32.UIAClientGridGetItem(gridPat, p.rows, 0)
	if b2 != 0 {
		win32.UIAClientRelease(b2)
	}
	b3, hrC3 := win32.UIAClientGridGetItem(gridPat, probeRow, p.cols)
	if b3 != 0 {
		win32.UIAClientRelease(b3)
	}
	p.outRowHR1, p.outRowHR2, p.outColHR = hrO1, hrO2, hrC3

	if probeOff {
		p.offQueried = true
		offEl, hrOff := win32.UIAClientGridGetItem(gridPat, offRow, 0)
		p.offHR, p.offIsNil = hrOff, offEl == 0
		if offEl != 0 {
			win32.UIAClientRelease(offEl)
		}
	}
	return p
}

func p36VisibleHeaders(cols []widget.Column) []string {
	out := []string{}
	for _, c := range cols {
		if !c.Hidden {
			out = append(out, c.Label)
		}
	}
	return out
}

func p36CheckGridCommon(p p36CellProbe, ok bool) error {
	if !ok || p.err != nil {
		return p36Err("grid client query failed ok=%v err=%v", ok, p.err)
	}
	if p.propRows != p.rows || p.propCols != p.cols {
		return p36Err("Grid pattern counts != property counts")
	}
	if p.getRow != p.propRow || p.getCol != p.propCol || p.rowSpan != 1 || p.colSpan != 1 {
		return p36Err("GridItem pattern coords != property coords or spans != 1")
	}
	if !p.containsGrid || !p.contRTIDSame {
		return p36Err("ContainingGrid relationship mismatch: cmp=%v rtid=%v", p.containsGrid, p.contRTIDSame)
	}
	if p.headerMiss != 0 || p.hasCellBody {
		return p36Err("header/cell-body exposure wrong: missingHeader=%d hasCellBody=%v", p.headerMiss, p.hasCellBody)
	}
	if p.outRowHR1 >= 0 || p.outRowHR2 >= 0 || p.outColHR >= 0 {
		return p36Err("out-of-range GetItem not rejected: %x %x %x",
			uint32(p.outRowHR1), uint32(p.outRowHR2), uint32(p.outColHR))
	}
	if p.offQueried && !(p.offIsNil && p.offHR <= 0) {
		return p36Err("offscreen GetItem returned materialized element: hr=0x%x isNil=%v", uint32(p.offHR), p.offIsNil)
	}
	return nil
}

func TestP36VirtualTable(t *testing.T) {
	colsInit := []widget.Column{
		{Key: 201, Label: "编号", Width: 120},
		{Key: 202, Label: "名称", Width: 160},
		{Key: 203, Label: "等级", Width: 110},
		{Key: 204, Label: "状态", Width: 140},
	}
	v := &p36TableViewImpl{cols: colsInit, src: &p36OrderSource{}, total: 1_000_000}
	baseLive := win32.LiveSimpleProviderCount()
	baseProxies := win32.LiveUIAProxyCount()
	client := startP36UIAClient(t)
	defer client.close()

	title := p36UniqueTitle("P36VirtualTable")
	var hwnd uintptr
	var flowErr error
	var nodes1M int

	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: title, Width: 780, Height: 440, Theme: gfx.DefaultTheme(false)}, v)
		if err != nil {
			return err
		}
		hwnd = p36FindMainHWND(w, title)
		if hwnd == 0 {
			w.Close()
			return p36Err("no hwnd")
		}
		p36DrawNow(w)

		checkStep := func(probeRow, probeCol, offRow int32, probeOff bool, expectRows, expectCols, expectNodes int, extra func(p36CellProbe) error) func(next func(error)) {
			return func(next func(error)) {
				headers := p36VisibleHeaders(v.cols)
				rk0, cc0 := v.src.rowKeyCalls, v.src.cellCalls
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) p36CellProbe {
					return p36ProbeGridOnClient(auto, hwnd, probeRow, probeCol, offRow, probeOff, headers)
				}, func(p p36CellProbe, ok bool) error {
					if err := p36CheckGridCommon(p, ok); err != nil {
						return err
					}
					if p.rows != int32(expectRows) || p.cols != int32(expectCols) {
						return p36Err("Grid totals got %dx%d want %dx%d", p.rows, p.cols, expectRows, expectCols)
					}
					if expectNodes >= 0 && p.subtreeNodes != expectNodes {
						return p36Err("table subtree nodes changed: got %d want %d (must be viewport-only)", p.subtreeNodes, expectNodes)
					}
					if v.src.rowKeyCalls != rk0 || v.src.cellCalls != cc0 {
						return p36Err("semantic client queries caused source reads: rowKeys=%d cells=%d",
							v.src.rowKeyCalls-rk0, v.src.cellCalls-cc0)
					}
					if v.buildRK != 0 || v.buildCC != 0 {
						return p36Err("AccessibilityTreeNodes did non-zero source reads: rk=%d cc=%d", v.buildRK, v.buildCC)
					}
					if extra != nil {
						return extra(p)
					}
					return nil
				}, next)
			}
		}

		steps := []func(next func(error)){
			// 1. Initial 1M grid semantics + offscreen unmaterialized row probe.
			func(next func(error)) {
				v.table.Offset = 0
				p36DrawNow(w)
				probeRow := int32(v.table.Offset + 2)
				nodes1M = len(v.nodes)
				t.Logf("P36 1M viewport table nodes=%d", nodes1M)
				checkStep(probeRow, 1, probeRow+500000, true, 1_000_000, 4, -1, func(p p36CellProbe) error {
					if p.getRow != probeRow || p.getCol != 1 {
						return p36Err("absolute row/col wrong at initial: got (%d,%d) want (%d,1)", p.getRow, p.getCol, probeRow)
					}
					if p.subtreeNodes != nodes1M {
						return p36Err("subtree node count mismatch")
					}
					return nil
				})(next)
			},
			// 2. 1000-row source at same viewport produces identical node count (O(viewport), not O(total)).
			func(next func(error)) {
				v.total = 1000
				p36DrawNow(w)
				probeRow := int32(v.table.Offset + 1)
				checkStep(probeRow, 0, -1, false, 1000, 4, nodes1M, nil)(next)
			},
			// 3. Restore 1M and scroll to Offset=500000: GridItem.Row absolute, node count unchanged, row 5 offscreen.
			func(next func(error)) {
				v.total = 1_000_000
				v.table.Offset = 500_000
				p36DrawNow(w)
				probeRow := int32(v.table.Offset + 3)
				checkStep(probeRow, 1, 5, true, 1_000_000, 4, nodes1M, func(p p36CellProbe) error {
					if p.getRow != probeRow || p.offHR >= 0 && !p.offIsNil {
						return p36Err("scroll absolute index/offscreen mismatch: row=%d offHR=0x%x offNil=%v", p.getRow, uint32(p.offHR), p.offIsNil)
					}
					return nil
				})(next)
			},
			// 4. Hide column 1 -> ColumnCount=3 and colPos reindexed; restore.
			func(next func(error)) {
				v.cols[1].Hidden = true
				p36DrawNow(w)
				probeRow := int32(v.table.Offset + 1)
				checkStep(probeRow, 1, -1, false, 1_000_000, 3, -1, func(p p36CellProbe) error {
					if p.getCol != 1 {
						return p36Err("hidden column ordinal mismatch")
					}
					return nil
				})(next)
			},
			// 5. Reorder visible columns while col1 hidden: move last column to front; verify colPos 0 mapping.
			func(next func(error)) {
				// Current non-hidden order: 201, 203, 204 (202 hidden). Move 204 to front -> non-hidden [204, 201, 203].
				colsNew := []widget.Column{
					v.cols[3], // 204
					v.cols[0], // 201
					v.cols[1], // 202 hidden
					v.cols[2], // 203
				}
				v.cols = colsNew
				p36DrawNow(w)
				probeRow := int32(v.table.Offset + 1)
				checkStep(probeRow, 0, -1, false, 1_000_000, 3, -1, func(p p36CellProbe) error {
					if p.getCol != 0 || p.cols != 3 {
						return p36Err("reordered column index/count wrong")
					}
					return nil
				})(next)
			},
			// 6. Stable row key RuntimeId + absolute index update across sort swap (rows 0 & 1).
			func(next func(error)) {
				v.cols = []widget.Column{
					{Key: 201, Label: "编号", Width: 120},
					{Key: 202, Label: "名称", Width: 160},
					{Key: 203, Label: "等级", Width: 110},
					{Key: 204, Label: "状态", Width: 140},
				}
				v.table.Offset = 0
				v.src.swap01 = false
				p36DrawNow(w)
				var rtBefore []int32
				inner := []func(next func(error)){
					func(next func(error)) {
						p36ClientStep(client, w, 15*time.Second, func(auto uintptr) p36CellProbe {
							return p36ProbeGridOnClient(auto, hwnd, 0, 1, -1, false, p36VisibleHeaders(v.cols))
						}, func(p1 p36CellProbe, ok bool) error {
							if err := p36CheckGridCommon(p1, ok); err != nil {
								return err
							}
							if p1.getRow != 0 || len(p1.cellRTID) == 0 {
								return p36Err("pre-sort row/RTID invalid")
							}
							rtBefore = slices.Clone(p1.cellRTID)
							return nil
						}, next)
					},
					func(next func(error)) {
						v.src.swap01 = true
						p36DrawNow(w)
						p36ClientStep(client, w, 15*time.Second, func(auto uintptr) p36CellProbe {
							return p36ProbeGridOnClient(auto, hwnd, 1, 1, -1, false, p36VisibleHeaders(v.cols))
						}, func(p2 p36CellProbe, ok bool) error {
							if err := p36CheckGridCommon(p2, ok); err != nil {
								return err
							}
							if p2.getRow != 1 {
								return p36Err("post-sort absolute row index not updated: %d want 1", p2.getRow)
							}
							if !slices.Equal(rtBefore, p2.cellRTID) {
								return p36Err("cell RuntimeId changed for same stable row key across sort: %v -> %v", rtBefore, p2.cellRTID)
							}
							return nil
						}, next)
					},
				}
				p36RunSteps(w, inner, next)
			}, // 7. Nil labels fallback produces pure index labels with zero CellText body exposure.
			func(next func(error)) {
				v.nilLabels = true
				p36DrawNow(w)
				p36ClientStep(client, w, 15*time.Second, func(auto uintptr) int {
					rootElem, hr := win32.UIAClientElementFromHandle(auto, hwnd)
					if hr < 0 {
						return -1
					}
					defer win32.UIAClientRelease(rootElem)
					walker, _ := win32.UIAClientGetTreeWalker(auto, 0)
					if walker == 0 {
						return -1
					}
					defer win32.UIAClientRelease(walker)
					tb, te := p36WalkerChildByName(walker, rootElem, "百万数据表")
					if te != nil || tb == 0 {
						return -1
					}
					defer win32.UIAClientRelease(tb)
					names, _, err := p36WalkerCollectAll(walker, tb, 4096)
					if err != nil {
						return -1
					}
					for _, nm := range names {
						if strings.Contains(nm, "CELL_BODY") {
							return -2
						}
					}
					return len(names)
				}, func(n int, ok bool) error {
					if !ok || n < 10 {
						return p36Err("nil-label fallback failed: n=%d ok=%v", n, ok)
					}
					return nil
				}, next)
			},
		}
		p36RunSteps(w, steps, func(err error) {
			flowErr = err
			w.Close()
		})
		return nil
	})
	if err != nil && flowErr == nil {
		t.Fatalf("host.Run error: %v", err)
	}
	if flowErr != nil {
		t.Fatal(flowErr)
	}

	deadline := time.Now().Add(3 * time.Second)
	for (win32.LiveSimpleProviderCount() != baseLive || win32.LiveUIAProxyCount() != baseProxies) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if win32.LiveSimpleProviderCount() != baseLive || win32.LiveUIAProxyCount() != baseProxies {
		t.Fatalf("provider/proxy baseline mismatch: %d/%d", win32.LiveSimpleProviderCount(), win32.LiveUIAProxyCount())
	}
}
