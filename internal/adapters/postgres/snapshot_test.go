package postgres

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

// fakeRows 是可编程的 rowSource，用于快照构建的单元测试。
type fakeRows struct {
	fields     []pgconn.FieldDescription
	values     [][]any // 每行的值；为 nil 时模拟读值失败
	nextErr    error   // Values() 返回的错误
	finalErr   error   // Err() 的流错误
	tag        pgconn.CommandTag
	idx        int
	nextClosed bool
}

func (f *fakeRows) FieldDescriptions() []pgconn.FieldDescription {
	return f.fields
}

func (f *fakeRows) Next() bool {
	if f.idx >= len(f.values) {
		return false
	}
	f.idx++
	return true
}

func (f *fakeRows) Values() ([]any, error) {
	if f.nextErr != nil {
		return nil, f.nextErr
	}
	return f.values[f.idx-1], nil
}

func (f *fakeRows) Err() error { return f.finalErr }

func (f *fakeRows) CommandTag() pgconn.CommandTag { return f.tag }

func fd(name string) pgconn.FieldDescription {
	return pgconn.FieldDescription{Name: name, DataTypeOID: 25} // text OID
}

func intFD(name string) pgconn.FieldDescription {
	return pgconn.FieldDescription{Name: name, DataTypeOID: 23} // int4 OID
}

func target() core.Target {
	return core.Target{AssetID: core.NewAssetID(), Driver: core.DriverPostgres, Database: "demo"}
}

func TestPreviewTruncation(t *testing.T) {
	rows := &fakeRows{
		fields: []pgconn.FieldDescription{fd("v")},
		values: make([][]any, 11), // 11 行数据，上限 10
	}
	for i := range rows.values {
		rows.values[i] = []any{"r"}
	}
	snap, err := buildSnapshot(rows, 10, target(), "SELECT v FROM t", core.PermissionReadOnly, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Truncated {
		t.Fatal("应标记截断")
	}
	if len(snap.Rows) != 10 || snap.ReadRows != 10 {
		t.Fatalf("应保留上限行数: %d/%d", len(snap.Rows), snap.ReadRows)
	}
	if !strings.Contains(snap.Notice, "10") {
		t.Fatalf("截断提示应包含上限: %s", snap.Notice)
	}
}

func TestExactlyAtLimitNotTruncated(t *testing.T) {
	rows := &fakeRows{
		fields: []pgconn.FieldDescription{fd("v")},
		values: make([][]any, 10),
	}
	for i := range rows.values {
		rows.values[i] = []any{"r"}
	}
	snap, err := buildSnapshot(rows, 10, target(), "", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Truncated || snap.Notice != "" {
		t.Fatalf("恰好达到上限不应截断: %+v", snap)
	}
	if len(snap.Rows) != 10 {
		t.Fatalf("行数错误: %d", len(snap.Rows))
	}
}

func TestZeroRowsIsLegal(t *testing.T) {
	rows := &fakeRows{fields: []pgconn.FieldDescription{fd("v")}}
	snap, err := buildSnapshot(rows, 10, target(), "SELECT 1 WHERE false", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rows) != 0 || snap.ReadRows != 0 || snap.Truncated {
		t.Fatalf("零行快照错误: %+v", snap)
	}
	if len(snap.Columns) != 1 || snap.Columns[0].Name != "v" {
		t.Fatalf("零行应保留列定义: %+v", snap.Columns)
	}
}

func TestNullVsEmptyString(t *testing.T) {
	rows := &fakeRows{
		fields: []pgconn.FieldDescription{fd("a"), fd("b"), fd("c")},
		values: [][]any{{nil, "", "值"}},
	}
	snap, err := buildSnapshot(rows, 10, target(), "", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	cell := snap.Rows[0]
	if cell[0].Value != nil || cell[0].Text != "" {
		t.Fatalf("NULL 应为 nil 值与空文本: %+v", cell[0])
	}
	if cell[1].Value == nil || cell[1].Value != "" || cell[1].Text != "" {
		t.Fatalf("空串不应与 NULL 混淆: %+v", cell[1])
	}
	if cell[2].Text != "值" {
		t.Fatalf("中文值错误: %+v", cell[2])
	}
}

func TestTypedValues(t *testing.T) {
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := &fakeRows{
		fields: []pgconn.FieldDescription{intFD("n"), fd("f"), fd("t")},
		values: [][]any{{int32(42), "plain", when}},
	}
	snap, err := buildSnapshot(rows, 10, target(), "", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	row := snap.Rows[0]
	if row[0].Text != "42" || row[0].Value != int32(42) {
		t.Fatalf("整数格式化错误: %+v", row[0])
	}
	if row[2].Text != "2026-01-02 03:04:05" {
		t.Fatalf("时间格式化错误: %+v", row[2])
	}
	if len(snap.Columns) != 3 || snap.Columns[0].TypeName != "int4" || snap.Columns[1].TypeName != "text" {
		t.Fatalf("列类型错误: %+v", snap.Columns)
	}
}

func TestReadInterruption(t *testing.T) {
	// 读值失败。
	rows := &fakeRows{
		fields:  []pgconn.FieldDescription{fd("v")},
		values:  [][]any{nil},
		nextErr: errors.New("unexpected EOF"),
	}
	_, err := buildSnapshot(rows, 10, target(), "", "", time.Now())
	if err == nil {
		t.Fatal("读值中断应返回错误")
	}
	if !strings.Contains(err.(*core.Error).Message, "结果读取中断") {
		t.Fatalf("中断文案缺失: %s", err.(*core.Error).Message)
	}
	// 流错误（迭代后）。
	rows2 := &fakeRows{
		fields:   []pgconn.FieldDescription{fd("v")},
		values:   [][]any{{"x"}},
		finalErr: errors.New("conn busy / io timeout"),
	}
	_, err = buildSnapshot(rows2, 10, target(), "", "", time.Now())
	if err == nil {
		t.Fatal("流中断应返回错误")
	}
}

func TestCommandOnlyResult(t *testing.T) {
	rows := &fakeRows{tag: pgconn.NewCommandTag("SET")}
	snap, err := buildSnapshot(rows, 10, target(), "SET x", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rows) != 0 || len(snap.Columns) != 0 {
		t.Fatalf("无字段集应零行零列: %+v", snap)
	}
	if snap.Notice != "SET" {
		t.Fatalf("命令标签应进 Notice: %s", snap.Notice)
	}
}

func TestCompletedAtAndElapsed(t *testing.T) {
	rows := &fakeRows{
		fields: []pgconn.FieldDescription{fd("v")},
		values: [][]any{{"x"}},
	}
	started := time.Now()
	snap, err := buildSnapshot(rows, 10, target(), "", "", started)
	if err != nil {
		t.Fatal(err)
	}
	if snap.CompletedAt.Before(started) {
		t.Fatal("完成时间应不早于开始时间")
	}
	if snap.Elapsed < 0 {
		t.Fatal("耗时应非负")
	}
}
