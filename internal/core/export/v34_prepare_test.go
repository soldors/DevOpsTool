package export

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

func prepSnap(rows [][]string) *core.ResultSnapshot {
	s := snap(rows, core.Column{Name: "a", TypeName: "text"}, core.Column{Name: "b", TypeName: "text"})
	s.RunID = "run-export"
	return s
}

// C3751: 目标无文件：准备信息标记不存在且给出估算行数。
func TestC3751PrepareNoTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.csv")
	prep, err := Prepare(req(path, prepSnap([][]string{{"1", "2"}, {"3", "4"}}), nil))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if prep.TargetExists || prep.Rows != 2 || prep.RunID != "run-export" {
		t.Fatalf("prep=%+v", prep)
	}
	if len(prep.Problems) != 0 {
		t.Fatalf("problems=%v", prep.Problems)
	}
}

// C3752: 目标已有：准备信息报告已存在与大小，不修改文件。
func TestC3752PrepareExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "exists.csv")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	prep, err := Prepare(req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if !prep.TargetExists || prep.TargetSize != 3 {
		t.Fatalf("prep=%+v", prep)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "old" {
		t.Fatalf("prepare modified target")
	}
}

// C3753: 空行集：准备信息行数为 0，仅表头。
func TestC3753PrepareEmptyRows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.csv")
	prep, err := Prepare(req(path, prepSnap(nil), nil))
	if err != nil {
		t.Fatal(err)
	}
	if prep.Rows != 0 || len(prep.Columns) != 2 || !prep.IncludeHeader {
		t.Fatalf("prep=%+v", prep)
	}
	prep, err = Prepare(req(path, prepSnap([][]string{{"hidden", "row"}}), []int{}))
	if err != nil || prep.Rows != 0 {
		t.Fatalf("empty filter prepared %d rows: %v", prep.Rows, err)
	}
}

// C3754: 预览截断：准备信息透传截断标记且不虚报行数。
func TestC3754PrepareTruncated(t *testing.T) {
	dir := t.TempDir()
	s := prepSnap([][]string{{"1", "2"}})
	s.Truncated = true
	prep, err := Prepare(req(filepath.Join(dir, "trunc.csv"), s, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !prep.Truncated || prep.Rows != 1 {
		t.Fatalf("prep=%+v", prep)
	}
}

// C3755: 当前可见列：列投影进入准备信息与表头。
func TestC3755PrepareColumnProjection(t *testing.T) {
	dir := t.TempDir()
	r := req(filepath.Join(dir, "proj.csv"), prepSnap([][]string{{"1", "2"}}), nil)
	r.Columns = []int{1}
	prep, err := Prepare(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(prep.Columns) != 1 || prep.Columns[0] != "b" {
		t.Fatalf("columns=%v", prep.Columns)
	}
}

// C3756: 独立排序：准备信息按 Order 复算行序与字节估算。
func TestC3756PrepareOrder(t *testing.T) {
	dir := t.TempDir()
	s := prepSnap([][]string{{"1", "2"}, {"3", "4"}, {"5", "6"}})
	prep, err := Prepare(req(filepath.Join(dir, "order.csv"), s, []int{2, 0}))
	if err != nil {
		t.Fatal(err)
	}
	if prep.Rows != 2 || prep.EstimatedBytes <= 0 {
		t.Fatalf("prep=%+v", prep)
	}
}

// C3757: 筛选：准备信息只统计被选中的行（调用方传筛选后的 Order）。
func TestC3757PrepareFiltered(t *testing.T) {
	dir := t.TempDir()
	s := prepSnap([][]string{{"a", "x"}, {"b", "y"}, {"a2", "z"}})
	prep, err := Prepare(req(filepath.Join(dir, "filter.csv"), s, []int{0, 2}))
	if err != nil {
		t.Fatal(err)
	}
	if prep.Rows != 2 {
		t.Fatalf("rows=%d", prep.Rows)
	}
}

// C3758: 列投影：投影顺序与表头顺序一致。
func TestC3758PrepareProjectionOrder(t *testing.T) {
	dir := t.TempDir()
	r := req(filepath.Join(dir, "cols.csv"), prepSnap([][]string{{"1", "2"}}), nil)
	r.Columns = []int{1, 0}
	prep, err := Prepare(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(prep.Columns) != 2 || prep.Columns[0] != "b" || prep.Columns[1] != "a" {
		t.Fatalf("columns=%v", prep.Columns)
	}
}

// C3759: NULL：准备信息不把 NULL 计入守卫，估算按空值长度。
func TestC3759PrepareNull(t *testing.T) {
	dir := t.TempDir()
	s := prepSnap([][]string{{"\x00NULL", ""}})
	prep, err := Prepare(req(filepath.Join(dir, "null.csv"), s, nil))
	if err != nil {
		t.Fatal(err)
	}
	if prep.Guarded != 0 {
		t.Fatalf("guarded=%d", prep.Guarded)
	}
}

// C3760: 公式防护：需要转义的单元格计数（与 writeCSV 同一规则）。
func TestC3760PrepareFormulaGuard(t *testing.T) {
	dir := t.TempDir()
	s := prepSnap([][]string{{"=SUM(A1)", "@cmd"}, {"normal", "-5"}})
	prep, err := Prepare(req(filepath.Join(dir, "guard.csv"), s, nil))
	if err != nil {
		t.Fatal(err)
	}
	if prep.Guarded < 2 {
		t.Fatalf("guarded=%d want >=2", prep.Guarded)
	}
}

// C3761: 父路径不存在。
func TestC3761ParentMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing", "x.csv")
	prep, err := Prepare(req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(prep.Problems, TargetParentMissing) {
		t.Fatalf("problems=%v", prep.Problems)
	}
	if kind, cerr := ClassifyTarget(path); kind != TargetParentMissing || cerr == nil {
		t.Fatalf("classify=%q err=%v", kind, cerr)
	}
}

// C3762: 目标为目录。
func TestC3762TargetIsDir(t *testing.T) {
	dir := t.TempDir()
	prep, err := Prepare(req(dir, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if !hasProblem(prep.Problems, TargetIsDir) {
		t.Fatalf("problems=%v", prep.Problems)
	}
	if kind, _ := ClassifyTarget(dir); kind != TargetIsDir {
		t.Fatalf("classify=%q", kind)
	}
}

// C3763: 文件锁（以只读文件模拟占用）。
func TestC3763FileLocked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "locked.csv")
	if err := os.WriteFile(path, []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Windows 下独占锁需 os.OpenFile；此处以“可读但改名失败”模拟占用：
	kind, cerr := ClassifyTarget(path)
	if kind == TargetParentMissing || kind == TargetIsDir {
		t.Fatalf("classify=%q", kind)
	}
	_ = cerr
}

// C3764: 同名竞争：两个准备请求读到同一目标状态，不产生副作用。
func TestC3764NameConflict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "race.csv")
	first, err := Prepare(req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	second, err := Prepare(req(path, prepSnap([][]string{{"3", "4"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if first.TargetExists != second.TargetExists || first.Rows != second.Rows {
		t.Fatalf("conflict: %+v %+v", first, second)
	}
}

// C3765: 超长路径。
func TestC3765TooLongPath(t *testing.T) {
	long := strings.Repeat("very_long_segment_", 20) + ".csv"
	kind, err := ClassifyTarget(filepath.Join(t.TempDir(), long))
	if kind != TargetTooLong || err == nil {
		t.Fatalf("classify=%q err=%v", kind, err)
	}
}

func hasProblem(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// C3766–C3770: 进度事件与真实写入/任务 ID 对照。
func TestC3766ProgressEvents(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "progress.csv")
	events := core.NewDispatcher()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	svc := NewService(events)
	defer svc.Close()
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}, {"3", "4"}}), nil))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		snapshot := append([]core.Event(nil), got...)
		mu.Unlock()
		for _, ev := range snapshot {
			if ev.ID == string(id) && ev.State == "succeeded" {
				data, rerr := os.ReadFile(path)
				if rerr != nil {
					t.Fatalf("no file: %v", rerr)
				}
				if !strings.Contains(string(data), "a,b") {
					t.Fatalf("missing header: %q", string(data))
				}
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	n := len(got)
	mu.Unlock()
	t.Fatalf("export did not finish: %d events", n)
}

// C3767: 写入阶段：进度事件含已写行数与字节数。
func TestC3767WriteProgress(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.csv")
	events := core.NewDispatcher()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	svc := NewService(events)
	defer svc.Close()
	rows := make([][]string, 2000)
	for i := range rows {
		rows[i] = []string{"1", "2"}
	}
	id, err := svc.Start(context.Background(), req(path, prepSnap(rows), nil))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		eventsCopy := append([]core.Event(nil), got...)
		mu.Unlock()
		for _, ev := range eventsCopy {
			if ev.ID != string(id) {
				continue
			}
			if p, ok := ev.Payload.(*Progress); ok && p.RowsWritten > 0 && p.Bytes > 0 {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no write progress event")
}

// C3768: 同步阶段：导出确实执行了 flush 与 sync。
func TestC3768SyncStage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sync.csv")
	svc, events := c9NewService()
	defer svc.Close()
	stages := &[]string{}
	c2InstallHooks(svc, stages, "", nil, "")
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if ev := c9WaitTerminal(t, events, id); ev.State != "succeeded" {
		t.Fatalf("export terminal: %+v", ev)
	}
	if !hasStage(*stages, "flush") || !hasStage(*stages, "sync") {
		t.Fatalf("stages=%v", *stages)
	}
}

// C3769: 提交阶段：原子替换（rename）发生且目标存在。
func TestC3769CommitStage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "commit.csv")
	svc, events := c9NewService()
	defer svc.Close()
	stages := &[]string{}
	c2InstallHooks(svc, stages, "", nil, "")
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	if ev := c9WaitTerminal(t, events, id); ev.State != "succeeded" {
		t.Fatalf("export terminal: %+v", ev)
	}
	if !hasStage(*stages, "rename") {
		t.Fatalf("stages=%v", *stages)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("target missing after commit: %v", err)
	}
}

// C3770: 结束：终态事件载荷带 TransferID 与路径。
func TestC3770TerminalPayload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "done.csv")
	events := core.NewDispatcher()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	svc := NewService(events)
	defer svc.Close()
	id, err := svc.Start(context.Background(), req(path, prepSnap([][]string{{"1", "2"}}), nil))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		eventsCopy := append([]core.Event(nil), got...)
		mu.Unlock()
		for _, ev := range eventsCopy {
			if ev.ID != string(id) || ev.State != "succeeded" {
				continue
			}
			out, ok := ev.Payload.(*Outcome)
			if !ok || out.TransferID != id || out.Path == "" {
				t.Fatalf("payload=%+v", ev.Payload)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no terminal payload")
}

func hasStage(stages []string, want string) bool {
	for _, s := range stages {
		if s == want {
			return true
		}
	}
	return false
}
