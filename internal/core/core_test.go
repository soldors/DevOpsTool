package core

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- ID 契约 ---

func TestNewIDUniquenessAndFormat(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 2000; i++ {
		id := NewID("asset")
		if !ValidID(id, "asset") {
			t.Fatalf("非法 ID 格式: %q", id)
		}
		if seen[id] {
			t.Fatalf("ID 重复: %q", id)
		}
		seen[id] = true
	}
}

func TestValidIDRejectsBadInput(t *testing.T) {
	for _, id := range []string{"", "asset", "asset-", "asset-ZZZ", "run-00", "assetx-00", "asset-00g"} {
		if ValidID(id, "asset") {
			t.Fatalf("应拒绝 %q", id)
		}
	}
	if !ValidID("asset-abcdef0123456789abcdef01", "asset") {
		t.Fatal("应接受合法 ID")
	}
}

func TestTypedIDFactories(t *testing.T) {
	cases := map[string]string{
		string(NewAssetID()):    "asset",
		string(NewSessionID()):  "sess",
		string(NewRunID()):      "run",
		string(NewTestID()):     "test",
		string(NewBrowseID()):   "browse",
		string(NewTransferID()): "xfers",
		string(NewRequestID()):  "req",
		string(NewSSHID()):      "ssh",
		string(NewHostKeyID()):  "hostk",
	}
	for id, prefix := range cases {
		if !ValidID(id, prefix) {
			t.Fatalf("%s 应以 %s 为前缀", id, prefix)
		}
	}
}

// --- 状态契约 ---

func TestRunTerminalStates(t *testing.T) {
	for _, s := range []RunState{RunSucceeded, RunFailed, RunCanceled, RunTimedOut} {
		if !s.Terminal() {
			t.Fatalf("%s 应为终态", s)
		}
	}
	for _, s := range []RunState{RunConnecting, RunRunning, RunCancelRequested} {
		if s.Terminal() {
			t.Fatalf("%s 不应为终态", s)
		}
	}
}

func TestRunTransitionTable(t *testing.T) {
	valid := map[RunState][]RunState{
		RunConnecting:      {RunRunning, RunCancelRequested, RunSucceeded, RunFailed, RunCanceled, RunTimedOut},
		RunRunning:         {RunCancelRequested, RunSucceeded, RunFailed, RunCanceled, RunTimedOut},
		RunCancelRequested: {RunSucceeded, RunFailed, RunCanceled, RunTimedOut},
	}
	for from, tos := range valid {
		for _, to := range tos {
			if !RunCanTransition(from, to) {
				t.Fatalf("%s→%s 应合法", from, to)
			}
		}
	}
	invalid := []struct{ from, to RunState }{
		{RunCancelRequested, RunRunning},
		{RunCancelRequested, RunCancelRequested},
		{RunSucceeded, RunRunning},
		{RunFailed, RunSucceeded},
		{RunCanceled, RunFailed},
		{RunTimedOut, RunCancelRequested},
		{RunRunning, RunConnecting},
		{RunState(""), RunRunning},
	}
	for _, c := range invalid {
		if RunCanTransition(c.from, c.to) {
			t.Fatalf("%s→%s 应非法", c.from, c.to)
		}
	}
}

// --- 错误契约 ---

func TestErrorClassification(t *testing.T) {
	base := errors.New("connection refused: host=127.0.0.1 port=5432")
	err := NewError(ErrAddress, "postgres.dial", "无法连接到服务器，请检查地址与端口", base)
	if !IsKind(err, ErrAddress) {
		t.Fatal("应识别 address 分类")
	}
	if IsKind(err, ErrAuth) {
		t.Fatal("分类不应混淆")
	}
	if !strings.Contains(err.Error(), "postgres.dial") || !strings.Contains(err.Error(), string(ErrAddress)) {
		t.Fatalf("Error() 应包含 op 与 kind: %v", err)
	}
	if !errors.Is(err, base) {
		t.Fatal("应保留底层错误链")
	}
	if KindOf(fmt.Errorf("wrap: %w", err)) != ErrAddress {
		t.Fatal("KindOf 应穿透包装")
	}
	if KindOf(errors.New("plain")) != ErrInternal {
		t.Fatal("未分类错误应返回 internal")
	}
}

func TestDistinguishableFailureKinds(t *testing.T) {
	kinds := []ErrorKind{ErrCanceled, ErrTimeout, ErrPermission, ErrAuth, ErrAddress, ErrTLS, ErrInvalid, ErrState, ErrNotFound, ErrStorage, ErrTruncated, ErrInternal}
	seen := map[ErrorKind]bool{}
	for _, k := range kinds {
		if seen[k] {
			t.Fatalf("类别重复: %s", k)
		}
		seen[k] = true
		if len(k) == 0 {
			t.Fatal("类别不能为空")
		}
	}
}

// --- 事件契约 ---

func TestDispatcherSequencesAndTerminalCleanup(t *testing.T) {
	d := NewDispatcher()
	var seqs []uint64
	cancel := d.Subscribe(func(ev Event) { seqs = append(seqs, ev.Seq) })

	for i := 0; i < 3; i++ {
		d.Publish(Event{Kind: EventRun, ID: "run-x", State: string(RunRunning)})
	}
	d.Publish(Event{Kind: EventRun, ID: "run-x", State: string(RunSucceeded)})
	if len(seqs) != 4 || seqs[0] != 1 || seqs[3] != 4 {
		t.Fatalf("同 ID 序号应连续递增: %v", seqs)
	}
	// 终态后序号从 1 重新开始（新任务复用该 ID 的概率为零，但 map 已清理）。
	d.Publish(Event{Kind: EventRun, ID: "run-x", State: string(RunRunning)})
	if seqs[len(seqs)-1] != 1 {
		t.Fatalf("终态后应清理序号: %v", seqs)
	}

	cancel()
	d.Publish(Event{Kind: EventRun, ID: "run-y", State: string(RunRunning)})
	if len(seqs) != 5 {
		t.Fatal("注销后不应收到事件")
	}
}

func TestDispatcherNonTerminalKindsKeepSeq(t *testing.T) {
	d := NewDispatcher()
	count := 0
	d.Subscribe(func(ev Event) { count++ })
	for i := 0; i < 5; i++ {
		d.Publish(Event{Kind: EventSSH, ID: "ssh-1", State: "data"})
	}
	if count != 5 {
		t.Fatalf("应收到 5 次: %d", count)
	}
	d.mu.Lock()
	n := d.seq["ssh-1"]
	d.mu.Unlock()
	if n != 5 {
		t.Fatalf("非终态类别应保留序号: %d", n)
	}
}

func TestDispatcherTimestampAndConcurrentPublish(t *testing.T) {
	d := NewDispatcher()
	var mu sync.Mutex
	got := 0
	d.Subscribe(func(ev Event) {
		if ev.At.IsZero() {
			t.Error("Publish 应填充时间")
		}
		mu.Lock()
		got++
		mu.Unlock()
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				d.Publish(Event{Kind: EventBrowse, ID: fmt.Sprintf("browse-%d", n), State: string(BrowseLoading)})
			}
		}(i)
	}
	wg.Wait()
	if got != 400 {
		t.Fatalf("并发发布应全部送达: %d", got)
	}
}

func TestDispatcherReset(t *testing.T) {
	d := NewDispatcher()
	count := 0
	d.Subscribe(func(ev Event) { count++ })
	d.Publish(Event{Kind: EventRun, ID: "run-1", State: string(RunRunning)})
	d.Reset()
	d.Publish(Event{Kind: EventRun, ID: "run-1", State: string(RunRunning)})
	if count != 1 {
		t.Fatalf("Reset 后旧订阅应失效: %d", count)
	}
}

func TestEventGenerationEcho(t *testing.T) {
	// 换代丢弃语义：请求携带 Generation，事件回显，UI 比较。
	d := NewDispatcher()
	generation := uint64(3)
	var received []Event
	d.Subscribe(func(ev Event) { received = append(received, ev) })
	d.Publish(Event{Kind: EventBrowse, ID: string(NewBrowseID()), Generation: generation, State: string(BrowseLoading)})
	d.Publish(Event{Kind: EventBrowse, ID: string(NewBrowseID()), Generation: generation + 1, State: string(BrowseLoading)})
	current := generation + 1
	stale := 0
	for _, ev := range received {
		if ev.Generation != current {
			stale++
		}
	}
	if stale != 1 {
		t.Fatalf("应识别 1 条过期事件: %d", stale)
	}
}

// --- 模型契约 ---

func TestResultSnapshotImmutabilityByContract(t *testing.T) {
	// 快照发布后服务不再修改；此测试验证字段在构造时即完整。
	snap := &ResultSnapshot{
		RunID:       NewRunID(),
		Target:      Target{AssetID: NewAssetID(), Driver: DriverPostgres, ReadOnly: true},
		Columns:     []Column{{Name: "id", TypeName: "int4"}},
		Rows:        []Row{{{Value: int64(1), Text: "1"}}},
		ReadRows:    1,
		Elapsed:     1500 * time.Millisecond,
		CompletedAt: time.Now(),
	}
	if len(snap.Rows) != 1 || snap.Rows[0][0].Value != int64(1) {
		t.Fatal("快照数据不完整")
	}
	if snap.ReadRows != len(snap.Rows) {
		t.Fatal("ReadRows 应与行数一致（未截断时）")
	}
}
