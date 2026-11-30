package datatransfer

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestXLSXSharedStringsAndSheetSelection(t *testing.T) {
	path := writeImportXLSX(t, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="first" sheetId="1" r:id="rId1"/><sheet name="second" sheetId="2" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>head</t></si><si><r><t>line</t></r><r><t>break</t></r><rPh><t>phonetic</t></rPh></si><si><t>second-value</t></si></sst>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c></row><row r="2"><c r="A2" t="s"><v>1</v></c></row></sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml":   `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>head2</t></is></c></row><row r="2"><c r="A2" t="s"><v>2</v></c></row></sheetData></worksheet>`,
	})
	sheets, err := XLSXSheets(path)
	if err != nil || len(sheets) != 2 || sheets[1].Path != "xl/worksheets/sheet2.xml" {
		t.Fatalf("sheets=%+v err=%v", sheets, err)
	}
	header, err := StreamXLSX(path, "second", func(row []string, line int) error {
		if line != 2 || len(row) != 1 || row[0] != "second-value" {
			t.Fatalf("row=%v line=%d", row, line)
		}
		return nil
	})
	if err != nil || len(header) != 1 || header[0] != "head2" {
		t.Fatalf("header=%v err=%v", header, err)
	}
	header, err = StreamXLSX(path, "first", func(row []string, line int) error {
		if line != 2 || row[0] != "linebreak" {
			t.Fatalf("rich row=%v line=%d", row, line)
		}
		return nil
	})
	if err != nil || header[0] != "head" {
		t.Fatalf("first header=%v err=%v", header, err)
	}
}

func TestXLSXMalformedTailIsReturned(t *testing.T) {
	path := writeImportXLSX(t, map[string]string{
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="sheet" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>a</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>b</t></is></c></row>`,
	})
	if _, err := StreamXLSX(path, "sheet", func([]string, int) error { return nil }); err == nil {
		t.Fatal("malformed XLSX tail was ignored")
	}
}

func TestImportCSVFileGB18030PreviewIsBounded(t *testing.T) {
	var content strings.Builder
	content.WriteString("名称,值\n")
	for row := 0; row < 100; row++ {
		content.WriteString("中文,值\n")
	}
	encoded, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(content.String()))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "gb18030.csv")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	headers, preview, encoding, delimiter, err := ImportCSVFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(headers) != 2 || headers[0] != "名称" || len(preview) != 50 || preview[0][0] != "中文" || encoding != "GB18030" || delimiter != ',' {
		t.Fatalf("headers=%v preview=%d encoding=%s delimiter=%q", headers, len(preview), encoding, delimiter)
	}
}

func TestXLSXRejectsOutOfRangeCoordinates(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "column", body: `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>head</t></is></c></row><row r="2"><c r="XFE2" t="inlineStr"><is><t>bad</t></is></c></row></sheetData></worksheet>`},
		{name: "row", body: `<worksheet><sheetData><row r="1048577"><c r="A1048577" t="inlineStr"><is><t>bad</t></is></c></row></sheetData></worksheet>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeImportXLSX(t, map[string]string{
				"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="sheet" sheetId="1" r:id="rId1"/></sheets></workbook>`,
				"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
				"xl/worksheets/sheet1.xml":   tc.body,
			})
			called := false
			if _, err := StreamXLSX(path, "sheet", func([]string, int) error { called = true; return nil }); err == nil || called {
				t.Fatalf("err=%v called=%v", err, called)
			}
		})
	}
}

func TestXLSXRejectsImplicitCoordinateOverflow(t *testing.T) {
	var cells strings.Builder
	for i := 0; i < xlsxMaxColumns+1; i++ {
		cells.WriteString("<c/>")
	}
	cases := []struct {
		name string
		body string
	}{
		{name: "column", body: `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>head</t></is></c></row><row r="2">` + cells.String() + `</row></sheetData></worksheet>`},
		{name: "row", body: `<worksheet><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>head</t></is></c></row><row r="1048576"></row><row></row></sheetData></worksheet>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeImportXLSX(t, map[string]string{
				"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="sheet" sheetId="1" r:id="rId1"/></sheets></workbook>`,
				"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
				"xl/worksheets/sheet1.xml":   tc.body,
			})
			if _, err := StreamXLSX(path, "sheet", func([]string, int) error { return nil }); err == nil {
				t.Fatal("implicit coordinate overflow was ignored")
			}
		})
	}
}

func TestXLSXSharedStringBudgetsAreEnforced(t *testing.T) {
	reader := importXLSXZipReader(t, map[string]string{"xl/sharedStrings.xml": `<sst><si><t>abc</t></si></sst>`})
	if _, err := readXLSXSharedStringsBounded(reader, 2, 1, 1024); err == nil {
		t.Fatal("shared string byte budget was ignored")
	}
	if _, err := readXLSXSharedStringsBounded(reader, 3, 0, 1024); err == nil {
		t.Fatal("shared string count budget was ignored")
	}
	if _, err := readXLSXSharedStringsBounded(reader, 3, 1, 8); err == nil {
		t.Fatal("shared string XML byte budget was ignored")
	}
	values, err := readXLSXSharedStringsBounded(reader, 3, 1, 1024)
	if err != nil || len(values) != 1 || values[0] != "abc" {
		t.Fatalf("values=%v err=%v", values, err)
	}
}

func TestXLSXBudgetReaderAllowsExactBoundary(t *testing.T) {
	reader := &xlsxBudgetReader{reader: strings.NewReader("abc"), remaining: 3}
	buffer := make([]byte, 3)
	if n, err := reader.Read(buffer); n != 3 || err != nil {
		t.Fatalf("first read n=%d err=%v", n, err)
	}
	if _, err := reader.Read(buffer); err != io.EOF {
		t.Fatalf("exact boundary err=%v", err)
	}
	reader = &xlsxBudgetReader{reader: strings.NewReader("abcd"), remaining: 3}
	if n, err := reader.Read(buffer); n != 3 || err != nil {
		t.Fatalf("first read n=%d err=%v", n, err)
	}
	if _, err := reader.Read(buffer); err == nil || err == io.EOF {
		t.Fatalf("overflow err=%v", err)
	}
}

func importXLSXZipReader(t *testing.T, files map[string]string) *zip.Reader {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return reader
}

func writeImportXLSX(t *testing.T, files map[string]string) string {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "source.xlsx")
	if err := os.WriteFile(path, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
