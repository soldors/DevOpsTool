package widget

import (
	"errors"
	"strings"
)

// p29Grid extends the basic stable-key grid with the batch-source interface
// used by batch/history tests.
type p29Grid struct {
	*p29BasicGrid
	version    uint64
	batchCalls int
	batchEdits int
	applyHook  func(version uint64, edits []TableBatchEdit) error
	recorded   []TableBatchEdit
}

func p29NewGrid(keys []uint64, text map[uint64]map[uint64]string) *p29Grid {
	return &p29Grid{p29BasicGrid: p29NewBasicGrid(keys, text), version: 1}
}

func (g *p29Grid) TableVersion() uint64 { return g.version }

// ApplyTableBatch is an atomic reference implementation for tests.
func (g *p29Grid) ApplyTableBatch(version uint64, edits []TableBatchEdit) error {
	g.batchCalls++
	if g.applyHook != nil {
		if err := g.applyHook(version, edits); err != nil {
			return err
		}
	}
	if version != g.version {
		return ErrBatchStale
	}
	seen := make(map[CellTarget]bool, len(edits))
	for _, e := range edits {
		t := CellTarget{Row: e.Row, Column: e.Column}
		if e.Row == 0 || e.Column == 0 || seen[t] {
			return ErrBatchConflict
		}
		seen[t] = true
		if g.text[e.Row][e.Column] != e.Old {
			return ErrBatchConflict
		}
	}
	if g.text == nil {
		g.text = make(map[uint64]map[uint64]string)
	}
	for _, e := range edits {
		if g.text[e.Row] == nil {
			g.text[e.Row] = make(map[uint64]string)
		}
		g.text[e.Row][e.Column] = strings.Clone(e.New)
	}
	g.recorded = append(g.recorded, edits...)
	g.batchEdits += len(edits)
	g.version++
	return nil
}

// p29RowsOnly hides the batch interface to exercise explicit rejection.
type p29RowsOnly struct{ grid *p29Grid }

func (p *p29RowsOnly) RowKey(i int) uint64               { return p.grid.RowKey(i) }
func (p *p29RowsOnly) CellText(i int, col uint64) string { return p.grid.CellText(i, col) }

type p29BatchErrorSource struct {
	*p29Grid
	err error
}

func (s *p29BatchErrorSource) ApplyTableBatch(uint64, []TableBatchEdit) error {
	s.batchCalls++
	if s.err == nil {
		return errors.New("p29 forced batch error")
	}
	return s.err
}
