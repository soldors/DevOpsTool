package datatransfer

import (
	"archive/zip"
	"os"
	"testing"
)

func openSharedTestTable(t *testing.T, files map[string]string) (*xlsxSharedStrings, func()) {
	t.Helper()
	path := writeImportXLSX(t, files)
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	table, err := openXLSXSharedStrings(&zr.Reader)
	if err != nil {
		zr.Close()
		t.Fatal(err)
	}
	return table, func() {
		if table != nil {
			table.Close()
		}
		zr.Close()
	}
}

func TestXLSXSharedStringsDiskBackedRichTextAndInline(t *testing.T) {
	table, cleanup := openSharedTestTable(t, map[string]string{
		"xl/sharedStrings.xml": `<sst><si><t>alpha</t></si><si><r><t>be</t></r><r><t>ta</t></r></si><si><t>alpha</t></si></sst>`,
	})
	defer cleanup()
	if table == nil {
		t.Fatal("shared table missing")
	}
	if got, err := table.Get(0); err != nil || got != "alpha" {
		t.Fatalf("0=%q err=%v", got, err)
	}
	if got, err := table.Get(1); err != nil || got != "beta" {
		t.Fatalf("rich text=%q err=%v", got, err)
	}
	if got, err := table.Get(2); err != nil || got != "alpha" {
		t.Fatalf("duplicate=%q err=%v", got, err)
	}
	name := table.file.Name()
	if err := table.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatalf("temp file not removed: %v", err)
	}
}

func TestXLSXStreamSharedIndexAndInlineValues(t *testing.T) {
	path := writeImportXLSX(t, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="数据" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/sharedStrings.xml":       `<sst><si><t>名称</t></si><si><t>值</t></si><si><t>甲</t></si></sst>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row><row r="2"><c r="A2" t="s"><v>2</v></c><c r="B2" t="inlineStr"><is><t>inline</t></is></c></row></sheetData></worksheet>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
	})
	headers, err := StreamXLSX(path, "数据", func(row []string, line int) error {
		if line != 2 || len(row) != 2 || row[0] != "甲" || row[1] != "inline" {
			t.Fatalf("row=%v line=%d", row, line)
		}
		return nil
	})
	if err != nil || len(headers) != 2 || headers[0] != "名称" {
		t.Fatalf("headers=%v err=%v", headers, err)
	}
}

func TestXLSXSharedIndexOutOfRange(t *testing.T) {
	path := writeImportXLSX(t, map[string]string{
		"xl/sharedStrings.xml":     `<sst><si><t>a</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>9</v></c></row></sheetData></worksheet>`,
	})
	if _, err := StreamXLSX(path, "", func([]string, int) error { return nil }); err == nil {
		t.Fatal("out-of-range shared string index was accepted")
	}
}

func TestXLSXSharedBadXMLLeavesNoTempFile(t *testing.T) {
	path := writeImportXLSX(t, map[string]string{
		"xl/sharedStrings.xml": `<sst><si><t>unterminated`,
	})
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	before := countTempSharedFiles(t)
	if _, err := openXLSXSharedStrings(&zr.Reader); err == nil {
		t.Fatal("bad sharedStrings XML was accepted")
	}
	if after := countTempSharedFiles(t); after != before {
		t.Fatalf("temporary shared files leaked: before=%d after=%d", before, after)
	}
}

func countTempSharedFiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if len(entry.Name()) >= len("opstool-xlsx-shared-") && entry.Name()[:len("opstool-xlsx-shared-")] == "opstool-xlsx-shared-" {
			count++
		}
	}
	return count
}
