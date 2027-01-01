package widget

// p29BasicGrid is a synthetic stable-key source used by the filter/layout
// tests. Batch-source fields and methods live in p29_batch_test_helpers so the
// feature commits remain independently compilable.
type p29BasicGrid struct {
	keys      []uint64
	text      map[uint64]map[uint64]string
	rowCalls  int
	cellCalls int
}

func p29NewBasicGrid(keys []uint64, text map[uint64]map[uint64]string) *p29BasicGrid {
	return &p29BasicGrid{keys: append([]uint64(nil), keys...), text: text}
}

func (g *p29BasicGrid) RowKey(i int) uint64 {
	g.rowCalls++
	if i < 0 || i >= len(g.keys) {
		return 0
	}
	return g.keys[i]
}

func (g *p29BasicGrid) CellText(i int, column uint64) string {
	g.cellCalls++
	if i < 0 || i >= len(g.keys) {
		return ""
	}
	if row := g.text[g.keys[i]]; row != nil {
		return row[column]
	}
	return ""
}

func (g *p29BasicGrid) resetCalls() { g.rowCalls, g.cellCalls = 0, 0 }
