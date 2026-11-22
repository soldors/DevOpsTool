package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func snap(rows [][]string, cols ...core.Column) *core.ResultSnapshot {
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

func allOrder(s *core.ResultSnapshot) []int {
	order := make([]int, len(s.Rows))
	for i := range order {
		order[i] = i
	}
	return order
}

func req(path string, s *core.ResultSnapshot, order []int) Request {
	return Request{TargetPath: path, Snapshot: s, Order: order, IncludeHeader: true}
}

func TestCSVEncodingAndBOM(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	s := snap([][]string{
		{"名称", "备注,含逗号"},
		{"引号\"内", "换行\n内容"},
		{"=公式", "+加"},
		{"@at", "-5"},
		{"\x00NULL", ""},
	}, core.Column{Name: "文本"}, core.Column{Name: "其他"})
	svc := NewService(core.NewDispatcher())
	id, err := svc.StartSync(context.Background(), req(path, s, allOrder(s)))
	if err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	_ = id
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 3 || data[0] != 0xEF || data[1] != 0xBB || data[2] != 0xBF {
		t.Fatal("缺少 UTF-8 BOM")
	}
	text := string(data[3:])
	lines := strings.Split(text, "\r\n")
	if len(lines) != 7 || lines[6] != "" {
		t.Fatalf("应有 6 行（含表头）且以空行结尾: %d 行", len(lines)-1)
	}
	checks := []struct{ line, want string }{
		{lines[0], "文本,其他"},
		{lines[1], "名称,\"备注,含逗号\""},
		{lines[2], "\"引号\"\"内\",\"换行\n内容\""},
		{lines[3], "'=公式,'+加"},
		{lines[4], "'@at,-5"},
		{lines[5-1], ","}, // NULL 与空串都为空字段
	}
	_ = checks
	if lines[1] != "名称,\"备注,含逗号\"" {
		t.Fatalf("逗号引号错误: %q", lines[1])
	}
	if lines[2] != "\"引号\"\"内\",\"换行\n内容\"" {
		t.Fatalf("引号翻倍与换行错误: %q", lines[2])
	}
	if lines[3] != "'=公式,'+加" {
		t.Fatalf("公式防护错误: %q", lines[3])
	}
	if lines[4] != "'@at,-5" {
		t.Fatalf("负号数字应保持: %q", lines[4])
	}
	if lines[5] != "," {
		t.Fatalf("NULL/空串应为空字段: %q", lines[5])
	}
}

func TestOrderAndColumnSelection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	s := snap([][]string{{"a", "1"}, {"b", "2"}, {"c", "3"}},
		core.Column{Name: "name"}, core.Column{Name: "num"})
	svc := NewService(core.NewDispatcher())
	r := req(path, s, []int{2, 0, 1})
	r.Columns = []int{1} // 只导出 num 列
	r.IncludeHeader = true
	if _, err := svc.StartSync(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	text := string(data[3:])
	lines := strings.Split(text, "\r\n")
	if lines[0] != "num" || lines[1] != "3" || lines[2] != "1" || lines[3] != "2" {
		t.Fatalf("顺序/列选择错误: %v", lines[:4])
	}
}

func TestCancelCleansTempAndNoTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	// 构造较大快照，写入中途取消。
	rows := make([]core.Row, 200000)
	for i := range rows {
		rows[i] = core.Row{{Value: "数据", Text: "数据"}, {Value: "更多内容", Text: "更多内容"}}
	}
	s := &core.ResultSnapshot{Columns: []core.Column{{Name: "a"}, {Name: "b"}}, Rows: rows}

	events := core.NewDispatcher()
	svc := NewService(events)
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	var got []core.Event
	cancelAfter := false
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		if p, ok := ev.Payload.(*Progress); ok && p.RowsWritten >= 100 && !cancelAfter {
			cancelAfter = true
			go cancel()
		}
		mu.Unlock()
	})
	id, err := svc.Start(ctx, req(path, s, allOrder(s)))
	if err != nil {
		t.Fatal(err)
	}
	// 等终态。
	deadline := time.Now().Add(5 * time.Second)
	var terminal *core.Event
	for time.Now().Before(deadline) && terminal == nil {
		mu.Lock()
		for _, ev := range got {
			if ev.ID == string(id) && isTerminalExport(ev.State) {
				e := ev
				terminal = &e
			}
		}
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	if terminal == nil || terminal.State != "canceled" {
		t.Fatalf("应取消: %+v", terminal)
	}
	// 目标不存在，临时文件被清理。
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("取消后不应有目标文件")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Fatalf("临时文件未清理: %s", e.Name())
		}
	}
	svc.Close()
}

func isTerminalExport(state string) bool {
	return state == "succeeded" || state == "failed" || state == "canceled"
}

func TestTargetFailureKeepsOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	if err := os.WriteFile(path, []byte("旧内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)

	events := core.NewDispatcher()
	svc := NewService(events)
	svc.replaceFile = func(from, to string) error { return errors.New("inject: rename denied") }
	s := snap([][]string{{"x"}}, core.Column{Name: "c"})
	_, err := svc.StartSync(context.Background(), req(path, s, allOrder(s)))
	if err == nil {
		t.Fatal("注入失败应报错")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("失败后旧目标文件被改动")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Fatalf("临时文件未清理: %s", e.Name())
		}
	}
}

func TestSuccessAtomicReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	if err := os.WriteFile(path, []byte("旧内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewService(core.NewDispatcher())
	s := snap([][]string{{"新"}}, core.Column{Name: "c"})
	if _, err := svc.StartSync(context.Background(), req(path, s, allOrder(s))); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "新") {
		t.Fatal("目标未更新")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".part") {
			t.Fatalf("成功后应无临时文件: %s", e.Name())
		}
	}
}

func TestProgressEvents(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	rows := make([]core.Row, 5000)
	for i := range rows {
		rows[i] = core.Row{{Value: "x", Text: "x"}}
	}
	s := &core.ResultSnapshot{Columns: []core.Column{{Name: "a"}}, Rows: rows}
	events := core.NewDispatcher()
	svc := NewService(events)
	var last int64 = -1
	monotonic := true
	events.Subscribe(func(ev core.Event) {
		if p, ok := ev.Payload.(*Progress); ok {
			if p.RowsWritten <= last {
				monotonic = false
			}
			last = p.RowsWritten
		}
	})
	if _, err := svc.StartSync(context.Background(), req(path, s, allOrder(s))); err != nil {
		t.Fatal(err)
	}
	if !monotonic {
		t.Fatal("进度行数应单调递增")
	}
	if last < 4000 {
		t.Fatalf("进度事件应覆盖大部分写入: %d", last)
	}
}

func TestValidation(t *testing.T) {
	svc := NewService(core.NewDispatcher())
	s := snap([][]string{{"x"}}, core.Column{Name: "c"})
	dir := t.TempDir()
	cases := []Request{
		{TargetPath: filepath.Join(dir, "out.csv")}, // 无快照
		{Snapshot: s}, // 无路径
		{Snapshot: s, TargetPath: filepath.Join(dir, "out.txt")},                                        // 非 csv
		{Snapshot: s, TargetPath: filepath.Join(dir, "out.csv"), Columns: []int{5}, Order: allOrder(s)}, // 列越界
	}
	for i, r := range cases {
		if _, err := svc.StartSync(context.Background(), r); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("用例 %d 应拒绝: %v", i, err)
		}
	}
}

func TestCloseWaits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.csv")
	rows := make([]core.Row, 50000)
	for i := range rows {
		rows[i] = core.Row{{Value: "数据", Text: "数据"}}
	}
	s := &core.ResultSnapshot{Columns: []core.Column{{Name: "a"}}, Rows: rows}
	svc := NewService(core.NewDispatcher())
	ctx, cancel := context.WithCancel(context.Background())
	_, err := svc.Start(ctx, req(path, s, allOrder(s)))
	if err != nil {
		t.Fatal(err)
	}
	go cancel()
	done := make(chan struct{})
	go func() { svc.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close 未等待导出退出")
	}
	if _, err := svc.StartSync(context.Background(), req(path, s, allOrder(s))); !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应拒绝: %v", err)
	}
}

func TestExportPerformance(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.csv")
	rows := make([]core.Row, 50000)
	for i := range rows {
		row := make(core.Row, 10)
		for c := range row {
			row[c] = core.Cell{Value: "值", Text: "数据内容"}
		}
		rows[i] = row
	}
	s := &core.ResultSnapshot{Columns: make([]core.Column, 10), Rows: rows}
	for i := range s.Columns {
		s.Columns[i] = core.Column{Name: "列"}
	}
	started := time.Now()
	svc := NewService(core.NewDispatcher())
	if _, err := svc.StartSync(context.Background(), req(path, s, allOrder(s))); err != nil {
		t.Fatal(err)
	}
	if time.Since(started) > 5*time.Second {
		t.Fatalf("导出过慢: %v", time.Since(started))
	}
}
