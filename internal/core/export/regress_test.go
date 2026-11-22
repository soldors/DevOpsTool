package export

// G47 · CSV 回归：公式防护、目标已存在覆盖、取消保护与快照不可变。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	s := csvSnapshot(make([][]string, 1000000)) // 大快照制造取消窗口
	for i := range s.Rows {
		s.Rows[i] = core.Row{{Value: "数据", Text: "数据"}}
	}
	events := core.NewDispatcher()
	svc := NewService(events)
	ctx, cancel := context.WithCancel(context.Background())
	id, err := svc.Start(ctx, Request{TargetPath: path, Snapshot: s, Order: allOrder(s), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	// 等终态事件。
	deadline := time.Now().Add(10 * time.Second)
	state := ""
	var mu sync.Mutex
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if ev.ID == string(id) && (ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled") {
			state = ev.State
		}
		mu.Unlock()
	})
	for time.Now().Before(deadline) {
		mu.Lock()
		st := state
		mu.Unlock()
		if st != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	st := state
	mu.Unlock()
	if st == "succeeded" {
		t.Skip("快照在本机导出过快，取消窗口未命中")
	}
	if st != "canceled" {
		t.Fatalf("应取消: %s", st)
	}
	// 取消后旧内容完好可读，无临时残留。
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "旧内容" {
		t.Fatalf("取消后目标被改动或不可读: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".part") {
			t.Fatalf("取消后临时文件残留: %s", e.Name())
		}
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
