package widget

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// DefaultTableTextMaxBytes bounds one TSV paste/fill input on both
	// architectures. TableTextLimits fields override these defaults positively.
	DefaultTableTextMaxBytes = 1 << 20
	DefaultTableTextMaxRows  = 4096
	DefaultTableTextMaxCols  = 256
	DefaultTableTextMaxCells = 65536
)

// TableTextLimits bounds TSV input and batch fill. A zero or negative field
// selects the corresponding DefaultTableText* value. Limits are checked while
// parsing and before any target is planned, using overflow-safe counting on
// 386 as well as amd64.
type TableTextLimits struct {
	MaxBytes int
	MaxRows  int
	MaxCols  int
	MaxCells int
}

func (l TableTextLimits) normalized() TableTextLimits {
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultTableTextMaxBytes
	}
	if l.MaxRows <= 0 {
		l.MaxRows = DefaultTableTextMaxRows
	}
	if l.MaxCols <= 0 {
		l.MaxCols = DefaultTableTextMaxCols
	}
	if l.MaxCells <= 0 {
		l.MaxCells = DefaultTableTextMaxCells
	}
	return l
}

var (
	// ErrTableTSVEmpty reports empty paste text.
	ErrTableTSVEmpty = errors.New("winui: empty TSV text")
	// ErrTableTSVQuote reports an unterminated quoted field or characters after
	// a closing quote before a tab/record separator/end of text.
	ErrTableTSVQuote = errors.New("winui: malformed TSV quoted field")
	// ErrTableTSVRagged reports rows with different column counts.
	ErrTableTSVRagged = errors.New("winui: TSV rows have different column counts")
	// ErrTableTSVLimit reports bytes/rows/columns/cells over the selected limits.
	ErrTableTSVLimit = errors.New("winui: TSV text exceeds limits")
)

// ParseTableTSV parses rectangular tab-separated text without touching any
// table or source. Rules:
//   - Fields are separated by a single tab; empty fields and empty strings are
//     preserved (a trailing tab creates an empty final field).
//   - Records end at CRLF, LF or a bare CR outside quoted fields. One terminal
//     record terminator is ignored (export round-trip). Additional blank
//     records (a line with no fields at all) become rows of empty fields padded
//     to the first row's width, so trailing blank lines stay rectangular. An
//     empty input is rejected.
//   - A field beginning with a double quote is quoted: tabs, CR/LF and doubled
//     quotes ("") are decoded; all other characters are literal. After the
//     closing quote only a tab, record separator or EOF is allowed. Quotes in an
//     unquoted field are literal.
//   - Every row must have the same positive column count.
//   - Bytes, rows, columns and total cells are bounded before/while allocating.
func ParseTableTSV(text string, limits TableTextLimits) ([][]string, error) {
	lim := limits.normalized()
	if text == "" {
		return nil, ErrTableTSVEmpty
	}
	if len(text) > lim.MaxBytes {
		return nil, fmt.Errorf("%w: bytes=%d limit=%d", ErrTableTSVLimit, len(text), lim.MaxBytes)
	}
	var rows [][]string
	var cells int64
	for i := 0; i < len(text); {
		if len(rows) >= lim.MaxRows {
			return nil, fmt.Errorf("%w: rows exceed %d", ErrTableTSVLimit, lim.MaxRows)
		}
		// A record that starts directly with a line break is a blank record.
		// Pad it to the established width as empty fields, so trailing blank
		// lines stay rectangular while one terminal newline after data is just
		// the record terminator consumed below.
		if text[i] == '\r' || text[i] == '\n' {
			width := 1
			if len(rows) > 0 {
				width = len(rows[0])
			}
			if width > lim.MaxCols {
				return nil, fmt.Errorf("%w: columns exceed %d", ErrTableTSVLimit, lim.MaxCols)
			}
			cells += int64(width)
			if cells > int64(lim.MaxCells) {
				return nil, fmt.Errorf("%w: cells exceed %d", ErrTableTSVLimit, lim.MaxCells)
			}
			rows = append(rows, make([]string, width))
			if text[i] == '\r' {
				i++
				if i < len(text) && text[i] == '\n' {
					i++
				}
			} else {
				i++
			}
			continue
		}
		row := make([]string, 0, min(lim.MaxCols, 8))
		for {
			if len(row) >= lim.MaxCols {
				return nil, fmt.Errorf("%w: columns exceed %d", ErrTableTSVLimit, lim.MaxCols)
			}
			var field string
			if i < len(text) && text[i] == '"' {
				i++
				var b strings.Builder
				closed := false
				for i < len(text) {
					c := text[i]
					if c == '"' {
						if i+1 < len(text) && text[i+1] == '"' {
							b.WriteByte('"')
							i += 2
							continue
						}
						i++
						closed = true
						break
					}
					b.WriteByte(c)
					i++
				}
				if !closed {
					return nil, ErrTableTSVQuote
				}
				if i < len(text) && text[i] != '\t' && text[i] != '\r' && text[i] != '\n' {
					return nil, fmt.Errorf("%w: unexpected byte after closing quote", ErrTableTSVQuote)
				}
				field = b.String()
			} else {
				start := i
				for i < len(text) && text[i] != '\t' && text[i] != '\r' && text[i] != '\n' {
					i++
				}
				field = text[start:i]
			}
			row = append(row, field)
			cells++
			if cells > int64(lim.MaxCells) {
				return nil, fmt.Errorf("%w: cells exceed %d", ErrTableTSVLimit, lim.MaxCells)
			}
			if i >= len(text) {
				break
			}
			if text[i] == '\t' {
				i++
				continue
			}
			if text[i] == '\r' {
				i++
				if i < len(text) && text[i] == '\n' {
					i++
				}
			} else if text[i] == '\n' {
				i++
			}
			break
		}
		if len(rows) > 0 && len(row) != len(rows[0]) {
			return nil, fmt.Errorf("%w: row %d columns=%d want=%d", ErrTableTSVRagged, len(rows), len(row), len(rows[0]))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// tableCellCount36Safe returns rows*cols only after proving the product fits
// both int and the cell limit. It never multiplies two untrusted ints before
// the division guard, so 386 cannot wrap or allocate from an overflowed count.
func tableCellCount36Safe(rows, cols, maxCells int) (int, bool) {
	if rows <= 0 || cols <= 0 || maxCells <= 0 {
		return 0, false
	}
	if rows > maxCells/cols {
		return 0, false
	}
	n := rows * cols
	if n < 0 || n > maxCells {
		return 0, false
	}
	return n, true
}
