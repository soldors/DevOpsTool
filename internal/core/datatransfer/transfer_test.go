package datatransfer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectDelimiterAndEncoding(t *testing.T) {
	if d := DetectDelimiter("a,b,c\n1,2,3"); d != ',' {
		t.Fatalf("comma=%q", d)
	}
	if d := DetectDelimiter("a\tb\tc\n1\t2\t3"); d != '\t' {
		t.Fatalf("tab=%q", d)
	}
	if d := DetectDelimiter("a;b;c"); d != ';' {
		t.Fatalf("semicolon=%q", d)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "gbk.csv")
	// 用 GB18030 编码中文表头写入。
	gbk, err := gb18030Bytes("列A,列B\n值1,值2\n")
	if err != nil {
		t.Skip(err)
	}
	os.WriteFile(path, gbk, 0o644)
	headers, preview, enc, delim, err := ImportCSVFile(path)
	if err != nil || enc != "GB18030" || delim != ',' || len(headers) != 2 || headers[0] != "列A" {
		t.Fatalf("gbk preview err=%v enc=%s delim=%q headers=%v", err, enc, delim, headers)
	}
	if len(preview) != 1 || preview[0][1] != "值2" {
		t.Fatalf("preview=%v", preview)
	}
}

func TestImportCSVFileStopsAtPreviewLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "many.csv")
	var b strings.Builder
	b.WriteString("id,name\n")
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&b, "%d,row-%d\n", i, i)
	}
	// 第 51 行之后放一个未闭合引号：若仍读完整文件会返回解析错误。
	b.WriteString("\"unterminated\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	headers, preview, enc, delim, err := ImportCSVFile(path)
	if err != nil {
		t.Fatalf("preview should stop before broken tail: %v", err)
	}
	if len(headers) != 2 || headers[1] != "name" || enc != "UTF-8" || delim != ',' {
		t.Fatalf("headers=%v enc=%s delim=%q", headers, enc, delim)
	}
	if len(preview) != 50 {
		t.Fatalf("preview rows=%d want 50", len(preview))
	}
}

func TestOpenCSVStreamStreamsGB18030(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gbk.csv")
	gbk, err := gb18030Bytes("名称,数量\n甲,1\n乙,2\n")
	if err != nil {
		t.Skip(err)
	}
	if err := os.WriteFile(path, gbk, 0o644); err != nil {
		t.Fatal(err)
	}
	stream, err := OpenCSVStream(path)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var got [][]string
	header, err := stream.Read(func(row []string, _ int) error {
		got = append(got, row)
		return nil
	})
	if err != nil || stream.Encoding != "GB18030" || stream.Delim != ',' {
		t.Fatalf("err=%v enc=%s delim=%q", err, stream.Encoding, stream.Delim)
	}
	if len(header) != 2 || header[0] != "名称" || len(got) != 2 || got[1][0] != "乙" {
		t.Fatalf("header=%v rows=%v", header, got)
	}
}

func TestInferColumnType(t *testing.T) {
	cases := []struct {
		values []string
		want   ColumnType
	}{
		{[]string{"00123", "00456"}, TypeText},     // 前导零编号
		{[]string{"168187419800000001"}, TypeText}, // 18 位订单号
		{[]string{"1", "42", "-7"}, TypeInteger},
		{[]string{"1.25", "3.5"}, TypeDecimal},
		{[]string{"2026-01-02"}, TypeDate},
		{[]string{"2026-01-02 03:04:05"}, TypeDateTime},
		{[]string{"张三", "李四"}, TypeText},
	}
	for _, tc := range cases {
		if got := InferColumnType(tc.values); got != tc.want {
			t.Fatalf("%v => %v want %v", tc.values, got, tc.want)
		}
	}
	if got := ColumnSQLType("mssql", TypeText, 20); !strings.HasPrefix(got, "NVARCHAR(") {
		t.Fatalf("mssql text=%q", got)
	}
	if got := ColumnSQLType("postgres", TypeInteger, 1); got != "BIGINT" {
		t.Fatalf("pg int=%q", got)
	}
}

func TestBatchRowsForParams(t *testing.T) {
	if got := BatchRowsForParams(171, "mssql", 500); got != 11 {
		t.Fatalf("171cols batch=%d want 11", got)
	}
	if got := BatchRowsForParams(3, "mssql", 500); got != 500 {
		t.Fatalf("small cols should honor requested: %d", got)
	}
	if got := BatchRowsForParams(10, "postgres", 500); got != 500 {
		t.Fatalf("pg batch=%d", got)
	}
}

func TestCSVEscapeAndInsert(t *testing.T) {
	if got := CSVEscape("a,b", ','); got != `"a,b"` {
		t.Fatalf("comma=%q", got)
	}
	if got := CSVEscape(`a"b`, ','); got != `"a""b"` {
		t.Fatalf("quote=%q", got)
	}
	if got := CSVEscape("a\nb", ','); got != `"a`+"\n"+`b"` {
		t.Fatalf("newline=%q", got)
	}
	if got := InsertSQLValue("mssql", "O'Brien", false); got != "'O''Brien'" {
		t.Fatalf("mssql=%q", got)
	}
	if got := InsertSQLValue("mysql", `a\b`, false); got != `'a\\b'` {
		t.Fatalf("mysql=%q", got)
	}
	rows := [][]string{{"1", "张三"}, {"2", "李四"}, {"3", "王五"}}
	batches := BuildInsertBatches("mssql", "dbo", "t", []string{"id", "name"}, rows, 2)
	if len(batches) != 2 || !strings.Contains(batches[0], "VALUES\n('1', '张三'),") {
		t.Fatalf("batches=%v", batches)
	}
	oracle := BuildInsertBatches("oracle", "S", "T", []string{"id"}, rows, 3)
	if len(oracle) != 1 || !strings.Contains(oracle[0], "INSERT ALL") || !strings.Contains(oracle[0], "SELECT 1 FROM dual;") {
		t.Fatalf("oracle=%v", oracle)
	}
}

func TestXLSXStreamRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.xlsx")
	header := []string{"交易时间", "微信订单号"}
	rows := [][]string{{"2026-01-02 03:04:05", "168187419800000001"}, {"2026-02-03 04:05:06", "168187419800000002"}}
	err := WriteXLSXStream(path, "对账数据", header, func(emit func([]string) error) error {
		for _, r := range rows {
			if err := emit(r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sheets, err := XLSXSheets(path)
	if err != nil || len(sheets) != 1 || sheets[0].Name != "对账数据" {
		t.Fatalf("sheets=%v err=%v", sheets, err)
	}
	var got [][]string
	head, err := StreamXLSX(path, "对账数据", func(row []string, line int) error {
		got = append(got, append([]string(nil), row...))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(head) != 2 || head[0] != "交易时间" {
		t.Fatalf("header=%v", head)
	}
	if len(got) != 2 || got[0][1] != "168187419800000001" {
		t.Fatalf("rows=%v", got)
	}
}

func TestPreviewImportXLSXStopsAtLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "many.xlsx")
	err := WriteXLSXStream(path, "数据", []string{"id", "name"}, func(emit func([]string) error) error {
		for i := 0; i < 60; i++ {
			if err := emit([]string{fmt.Sprint(i), fmt.Sprintf("row-%d", i)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	headers, rows, delim, enc, err := PreviewImport(path, "数据", 10)
	if err != nil || len(headers) != 2 || headers[0] != "id" || len(rows) != 10 || delim != 0 || enc != "" {
		t.Fatalf("err=%v headers=%v rows=%d delim=%q enc=%q", err, headers, len(rows), delim, enc)
	}
	if rows[9][1] != "row-9" {
		t.Fatalf("last preview row=%v", rows[9])
	}
}
