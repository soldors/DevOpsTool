package datatransfer

import (
	"archive/zip"
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestXLSXSharedScaleMeasurement 生成隔离的大样本并测量共享字符串表的内存与临时磁盘。
// 默认跳过；用 OPSTOOL_XLSX_SCALE=100000 或 1000000 启用。
func TestXLSXSharedScaleMeasurement(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("OPSTOOL_XLSX_SCALE"))
	if raw == "" {
		t.Skip("OPSTOOL_XLSX_SCALE 未设置")
	}
	rows, err := strconv.Atoi(raw)
	if err != nil || rows < 1000 {
		t.Fatalf("OPSTOOL_XLSX_SCALE=%q 无效", raw)
	}
	distinct := 200
	path := writeScaleSharedXLSX(t, rows, distinct)
	defer os.Remove(path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeFiles := sharedTempFiles(t)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	var peakHeap uint64
	count := 0
	tempPeak := int64(0)
	start := time.Now()
	header, err := StreamXLSX(path, "数据", func(row []string, line int) error {
		count++
		if count == 1 {
			for name := range sharedTempFiles(t) {
				if _, existed := beforeFiles[name]; existed {
					continue
				}
				if st, err := os.Stat(name); err == nil {
					tempPeak += st.Size()
				}
			}
		}
		if count%10000 == 0 {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > peakHeap {
				peakHeap = m.HeapAlloc
			}
		}
		return nil
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if peakHeap < after.HeapAlloc {
		peakHeap = after.HeapAlloc
	}
	left := 0
	for name := range sharedTempFiles(t) {
		if _, existed := beforeFiles[name]; !existed {
			left++
		}
	}
	t.Logf("rows=%d cols=%d file=%dMB elapsed=%s read=%d header=%v", rows, 2,
		info.Size()/(1<<20), elapsed.Round(time.Millisecond), count, header)
	t.Logf("heap: before=%dMB peak=%dMB after=%dMB totalAllocDelta=%dMB",
		before.HeapAlloc/(1<<20), peakHeap/(1<<20), after.HeapAlloc/(1<<20),
		(after.TotalAlloc-before.TotalAlloc)/(1<<20))
	t.Logf("temp shared strings: peak=%dMB leftover=%d", tempPeak/(1<<20), left)
	if count != rows {
		t.Fatalf("read %d rows want %d", count, rows)
	}
	if left != 0 {
		t.Fatalf("temporary shared files leaked: %d", left)
	}
	if after.HeapAlloc > 256<<20 {
		t.Fatalf("heap stayed too high: %d", after.HeapAlloc)
	}
}

func writeScaleSharedXLSX(t *testing.T, rows, distinct int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scale.xlsx")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name string, write func(w *bufio.Writer)) error {
		entry, err := zw.Create(name)
		if err != nil {
			return err
		}
		w := bufio.NewWriterSize(entry, 1<<20)
		write(w)
		return w.Flush()
	}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(add("xl/workbook.xml", func(w *bufio.Writer) {
		fmt.Fprint(w, `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="数据" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	}))
	must(add("xl/_rels/workbook.xml.rels", func(w *bufio.Writer) {
		fmt.Fprint(w, `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`)
	}))
	must(add("xl/sharedStrings.xml", func(w *bufio.Writer) {
		fmt.Fprint(w, `<sst>`)
		for i := 0; i < distinct+2; i++ {
			fmt.Fprintf(w, `<si><t>值-%d</t></si>`, i)
		}
		fmt.Fprint(w, `</sst>`)
	}))
	must(add("xl/worksheets/sheet1.xml", func(w *bufio.Writer) {
		fmt.Fprint(w, `<worksheet><sheetData>`)
		fmt.Fprint(w, `<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>`)
		for i := 0; i < rows; i++ {
			line := i + 2
			idx := 2 + i%distinct
			fmt.Fprintf(w, `<row r="%d"><c r="A%d" t="s"><v>%d</v></c><c r="B%d"><v>%d</v></c></row>`, line, line, idx, line, i)
			if i%10000 == 0 {
				w.Flush()
			}
		}
		fmt.Fprint(w, `</sheetData></worksheet>`)
	}))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func sharedTempFiles(t *testing.T) map[string]struct{} {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]struct{}{}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "opstool-xlsx-shared-") {
			out[filepath.Join(os.TempDir(), entry.Name())] = struct{}{}
		}
	}
	return out
}

func TestXLSXSharedStringsSpillToDisk(t *testing.T) {
	before := sharedTempFiles(t)
	var shared strings.Builder
	shared.WriteString("<sst>")
	const count = 5000
	for i := 0; i < count; i++ {
		fmt.Fprintf(&shared, "<si><t>%s-%d</t></si>", strings.Repeat("x", 800), i)
	}
	shared.WriteString("</sst>")
	var sheet strings.Builder
	sheet.WriteString(`<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c></row>`)
	for i := 0; i < count; i++ {
		fmt.Fprintf(&sheet, `<row r="%d"><c r="A%d" t="s"><v>%d</v></c></row>`, i+2, i+2, i)
	}
	sheet.WriteString("</sheetData></worksheet>")
	path := writeImportXLSX(t, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="数据" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       shared.String(),
		"xl/worksheets/sheet1.xml":   sheet.String(),
	})
	var tempPeak int64
	runtime.GC()
	var memBefore runtime.MemStats
	runtime.ReadMemStats(&memBefore)
	var memAfter runtime.MemStats
	if _, err := StreamXLSX(path, "", func(row []string, line int) error {
		if tempPeak == 0 {
			for name := range sharedTempFiles(t) {
				if _, existed := before[name]; existed {
					continue
				}
				if st, err := os.Stat(name); err == nil {
					tempPeak = st.Size()
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&memAfter)
	t.Logf("spill rows=%d tempPeak=%dMB heapBefore=%dMB heapAfter=%dMB totalAllocDelta=%dMB",
		count, tempPeak/(1<<20), memBefore.HeapAlloc/(1<<20), memAfter.HeapAlloc/(1<<20),
		(memAfter.TotalAlloc-memBefore.TotalAlloc)/(1<<20))
	if tempPeak < 1<<20 {
		t.Fatalf("shared strings did not spill to disk: %d bytes", tempPeak)
	}
	left := 0
	for name := range sharedTempFiles(t) {
		if _, existed := before[name]; !existed {
			left++
		}
	}
	if left != 0 {
		t.Fatalf("temporary shared files leaked: %d", left)
	}
}
