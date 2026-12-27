package export

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
	"testing"

	"opstool/internal/core"
)

func FuzzCSVExportFields(f *testing.F) {
	f.Add("=1+1", "+SUM(A1:A2)", "@cmd")
	f.Add("  =cmd|' /C calc'!A0", "\t=1", "\r\n@x")
	f.Add("-123.45", "-not-a-number", "ordinary")
	f.Add("a\"b,c\r\nd", "\x00withNul", string([]byte{0xff, 0xfe, ',', '"'}))
	f.Add("", "", "")
	f.Add(strings.Repeat("超长单行=", 20000), "=HYPERLINK(\"http://x\")", "tail")

	f.Fuzz(func(t *testing.T, c1, c2, c3 string) {
		for _, p := range []*string{&c1, &c2, &c3} {
			if len(*p) > 256*1024 {
				*p = (*p)[:256*1024]
			}
		}
		cols := []core.Column{{Name: c1}, {Name: c2}, {Name: c3}}
		// 覆盖短行（缺失列）与超长值/含 NUL/引号/换行的完整行。
		rows := []core.Row{
			{{Value: c2, Text: c2}},
			{{Value: c1, Text: c1}, {Value: nil, Text: c3}, {Value: c3, Text: c3}},
		}

		var buf bytes.Buffer
		bw := bufio.NewWriter(&buf)
		wantHeader := int64(0)
		var err error
		wantHeader, err = writeCSVHeader(bw, cols, nil)
		if err != nil {
			t.Fatal(err)
		}
		totalExpected := wantHeader
		for _, r := range rows {
			n, werr := writeCSVRow(bw, r, nil, len(cols))
			if werr != nil {
				t.Fatal(werr)
			}
			totalExpected += n
		}
		if err := bw.Flush(); err != nil {
			t.Fatal(err)
		}
		if totalExpected != int64(buf.Len()) {
			t.Fatalf("reported CSV bytes %d != actual %d", totalExpected, buf.Len())
		}
		// UTF-8 BOM 未在 writeCSVRow 层写入（由外层导出器写 BOM），直接按 RFC4180 严格解析。
		r := csv.NewReader(bytes.NewReader(buf.Bytes()))
		r.FieldsPerRecord = -1
		recs, err := r.ReadAll()
		if err != nil {
			t.Fatalf("exported CSV failed strict parse: %v", err)
		}
		if len(recs) != 1+len(rows) {
			t.Fatalf("CSV record count=%d want %d (buf len=%d)", len(recs), 1+len(rows), buf.Len())
		}
		for i, name := range []string{c1, c2, c3} {
			if got, want := recs[0][i], csvNormalizeNewlines(formulaGuard(name)); got != want {
				t.Fatalf("header[%d]=%q want %q", i, got, want)
			}
			if FormulaGuard(name) != formulaGuard(name) {
				t.Fatal("FormulaGuard wrapper diverged")
			}
		}
		for rIdx, row := range rows {
			gotRow := recs[1+rIdx]
			if len(gotRow) != len(cols) {
				t.Fatalf("row %d field count=%d want %d", rIdx, len(gotRow), len(cols))
			}
			for cIdx, cell := range row {
				text := ""
				if cell.Value != nil {
					text = cell.Text
				}
				want := csvNormalizeNewlines(formulaGuard(text))
				if gotRow[cIdx] != want {
					t.Fatalf("cell[%d][%d]=%q want %q", rIdx, cIdx, gotRow[cIdx], want)
				}
				// 公式注入前缀防护：危险前缀经导出解析后必须以单引号开头。
				if isFormulaDangerous(text) && !strings.HasPrefix(gotRow[cIdx], "'") {
					t.Fatalf("formula prefix not guarded: text=%q cell=%q", text, gotRow[cIdx])
				}
			}
		}

		// 索引子集导出（columns 非 nil）同样验证索引不越界与计数一致。
		bw2 := bufio.NewWriter(&buf)
		sub := []int{2, 0}
		before := buf.Len()
		n, err := writeCSVRow(bw2, rows[1], sub, len(cols))
		bw2.Flush()
		if err != nil || n != int64(buf.Len()-before) {
			t.Fatalf("subset writeCSVRow bytes mismatch: n=%d actual=%d err=%v", n, buf.Len()-before, err)
		}
	})
}

func csvNormalizeNewlines(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}

func isFormulaDangerous(text string) bool {
	trimmed := strings.TrimLeft(text, " ")
	if trimmed == "" {
		return false
	}
	switch trimmed[0] {
	case '=', '+', '@', '\t', '\r', '\n':
		return true
	case '-':
		_, err := strconv.ParseFloat(trimmed, 64)
		return err != nil
	}
	return false
}

func TestCSVFormulaGuardAndRoundTripEdges(t *testing.T) {
	// 超长单行 + 截断非法 UTF-8 + NUL + 公式注入前缀混合。
	longLine := strings.Repeat("A, \"B\"\r\n", 8192)
	dangerous := []string{"=1+1", "+1", "@x", "  =cmd", "\t=1", "\r=2", "\n=3", "-cmd|' /C calc'"}
	for _, d := range dangerous {
		g := formulaGuard(d)
		if !strings.HasPrefix(g, "'") || !isFormulaDangerous(d) {
			t.Fatalf("formulaGuard(%q)=%q not guarded", d, g)
		}
	}
	// 数值负数保持原语义，不前置单引号。
	if got := formulaGuard("-1234.5"); got != "-1234.5" {
		t.Fatalf("numeric negative modified: %q", got)
	}
	// NUL 与非法 UTF-8 字节直接写入再读取不 panic。
	var buf bytes.Buffer
	bw := bufio.NewWriter(&buf)
	row := core.Row{{Value: longLine + "\x00\xff", Text: longLine + "\x00\xff"}, {Value: "", Text: ""}}
	if _, err := writeCSVRow(bw, row, nil, 2); err != nil {
		t.Fatal(err)
	}
	bw.Flush()
	r := csv.NewReader(bytes.NewReader(buf.Bytes()))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil || len(recs) != 1 || len(recs[0]) != 2 {
		t.Fatalf("long/NUL row CSV roundtrip failed: err=%v len=%d", err, len(recs))
	}
}
