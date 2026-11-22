package export

// G47 · CSV 回归：公式防护、目标已存在覆盖、取消保护与快照不可变。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func csvSnapshot(rows [][]string) *core.ResultSnapshot {
	cols := []core.Column{{Name: "名称"}, {Name: "数值"}, {Name: "备注"}}
	out := make([]core.Row, len(rows))
	for i, r := range rows {
		row := make(core.Row, len(r))
		for j, v := range r {
			if v == "\x00NULL" {
				row[j] = core.Cell{Value: nil, Text: ""}
			} else {
				row[j] = core.Cell{Value: v, Text: v}
			}
		}
		out[i] = row
	}
	return &core.ResultSnapshot{RunID: core.NewRunID(), Columns: cols, Rows: out}
}

func TestRegressionFormulaGuardMatrix(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	s := csvSnapshot([][]string{
		{"=SUM(A1)", "-5", "+7"},
		{"@cmd", "\ttab", "正常"},
		{"NULL", "空串", ""},
	})
	svc := NewService(core.NewDispatcher())
	order := allOrder(s)
	_, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: s, Order: order, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data[3:]) // 去 BOM
	for _, guarded := range []string{"'=SUM(A1)", "'+7", "'@cmd", "'\ttab", "-5"} {
		if !strings.Contains(text, guarded) {
			t.Fatalf("缺少防护/保留形态 %q: %s", guarded, text)
		}
	}
}

func TestRegressionTargetExistsAndCancel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	// 目标已存在：取消后旧内容完好可读。
	if err := os.WriteFile(path, []byte("旧内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := csvSnapshot(make([][]string, 100000)) // 大快照制造取消窗口
	for i := range s.Rows {
		s.Rows[i] = core.Row{{Value: "数据", Text: "数据"}}
	}
	svc := NewService(core.NewDispatcher())
	ctx, cancel := context.WithCancel(context.Background())
	id, err := svc.Start(ctx, Request{TargetPath: path, Snapshot: s, Order: allOrder(s), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	deadline := time.Now().Add(5 * time.Second)
	var terminal *core.Event
	for time.Now().Before(deadline) {
		_ = id
		data, _ := os.ReadFile(path)
		if string(data) == "旧内容" {
			// 旧内容仍完好；等终态事件后退出。
			entries, _ := os.ReadDir(dir)
			tempLeft := false
			for _, e := range entries {
				if strings.Contains(e.Name(), ".part") {
					tempLeft = true
				}
			}
			if !tempLeft {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = terminal
	data, _ := os.ReadFile(path)
	if string(data) != "旧内容" {
		t.Fatalf("取消后目标被改动: %q", data[:12])
	}
}

func TestRegressionCSVDoesNotMutateSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	s := csvSnapshot([][]string{{"a", "1"}, {"b", "2"}})
	before := make([]core.Row, len(s.Rows))
	for i, row := range s.Rows {
		rowCopy := make(core.Row, len(row))
		for j, cell := range row {
			rowCopy[j] = cell
		}
		before[i] = rowCopy
	}
	svc := NewService(core.NewDispatcher())
	if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: s, Order: allOrder(s), IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	for i, row := range s.Rows {
		for j, cell := range row {
			if cell != before[i][j] {
				t.Fatalf("快照被导出修改: (%d,%d)", i, j)
			}
		}
	}
}
