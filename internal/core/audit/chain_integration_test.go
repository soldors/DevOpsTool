package audit

// G80 · 实际服务终态事件的完整审计关联回归。
//
// 用真实 httpsvc 与 ssh 适配器产生失败/取消/超时/断线终态，
// 经现有映射写入后按 CorrID 查齐整条尝试链：每条记录独立 RefID、
// 正确尝试序号；重复事件只落一条；冷重启读回一致。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/httpsvc"
	"opstool/internal/core/sshcfg"
)

type chainEvents struct {
	mu  sync.Mutex
	got []core.Event
}

func (c *chainEvents) subscribe(d *core.Dispatcher) {
	d.Subscribe(func(ev core.Event) {
		c.mu.Lock()
		c.got = append(c.got, ev)
		c.mu.Unlock()
	})
}

func (c *chainEvents) snapshot() []core.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]core.Event(nil), c.got...)
}

func octx() context.Context { return context.Background() }

// waitSending 等到第 n 个 sending 事件并返回其运行身份。
func waitSending(t *testing.T, got *chainEvents, n int) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		count := 0
		last := ""
		for _, ev := range got.snapshot() {
			if ev.Kind == core.EventHTTPRequest && ev.State == "sending" {
				count++
				last = ev.ID
			}
		}
		if count >= n {
			return last
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("未捕获第 %d 个 sending 事件", n)
	return ""
}

func TestHTTPServiceChainAuditReconciliation(t *testing.T) {
	// 同一冻结请求（绑定不变）发 4 次，服务端按命中序号给出不同行为：
	// 503 → 超时 → 挂起后取消 → 中断连接。
	var hits atomic.Int64
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch hits.Add(1) {
		case 1:
			http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
		case 2:
			time.Sleep(2 * time.Second)
		case 3:
			<-hang // 等待用户取消
		case 4:
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("无法劫持连接")
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close() // 断线：无响应
		default:
			io.WriteString(w, "recovered")
		}
	}))
	defer srv.Close()
	defer close(hang)

	events := core.NewDispatcher()
	svc := httpsvc.NewService(events)
	defer svc.Close()
	got := &chainEvents{}
	got.subscribe(events)

	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	recSvc := NewService(store)

	f := apicfg.FrozenRequest{
		RequestID: "cfg-chain-9", Method: apicfg.MethodGet,
		URL: srv.URL + "/res", TimeoutSec: 1, EnvironmentID: "env-prod",
	}
	const urlForAudit = "https://api.example.test/res" // 映射侧脱敏目标

	// 尝试 1：503（合法响应，status-error）。
	id1, resp1, err1 := svc.Send(octx(), f, core.Secrets{}, 0)
	if err1 != nil {
		t.Fatal(err1)
	}
	prev := httpsvc.OutcomeOf(f, id1, resp1, err1, 1)
	// 尝试 2：超时。
	_, _, _, err2 := svc.SendRetry(octx(), prev, f, core.Secrets{}, 0, httpsvc.RetryOptions{})
	if err2 == nil || !core.IsKind(err2, core.ErrTimeout) {
		t.Fatalf("尝试 2 应超时: %v", err2)
	}
	prev = httpsvc.OutcomeOf(f, "", nil, err2, 2)
	// 尝试 3：取消。
	type sendRes struct {
		id  core.RequestID
		err error
	}
	resCh := make(chan sendRes, 1)
	go func() {
		id, _, _, err := svc.SendRetry(octx(), prev, f, core.Secrets{}, 0, httpsvc.RetryOptions{})
		resCh <- sendRes{id, err}
	}()
	thirdID := waitSending(t, got, 3)
	svc.Cancel(thirdID)
	res3 := <-resCh
	if res3.err == nil || !core.IsKind(res3.err, core.ErrCanceled) {
		t.Fatalf("尝试 3 应取消: %v", res3.err)
	}
	prev = httpsvc.OutcomeOf(f, "", nil, res3.err, 3)
	// 尝试 4：断线。
	_, _, _, err4 := svc.SendRetry(octx(), prev, f, core.Secrets{}, 0, httpsvc.RetryOptions{})
	if err4 == nil {
		t.Fatal("尝试 4 应因断线失败")
	}

	// 现有映射写入全部终态事件（无需 Correlated-* 补齐）。
	terminals := 0
	for _, ev := range got.snapshot() {
		if ev.Kind != core.EventHTTPRequest {
			continue
		}
		switch ev.State {
		case "succeeded", "failed", "canceled":
			rec, ok := RecordForHTTP(ev, urlForAudit, ev.StartedAt)
			if !ok {
				t.Fatalf("终态 %s/%s 未映射", ev.ID, ev.State)
			}
			written, err := recSvc.RecordOnce(rec)
			if err != nil || !written {
				t.Fatalf("记录 %s 失败: written=%v err=%v", ev.ID, written, err)
			}
			terminals++
		}
	}
	if terminals != 4 {
		t.Fatalf("终态事件数 %d ≠ 4", terminals)
	}
	// 幂等：重复事件只落一条（取真实终态事件重放）。
	var firstTerminal core.Event
	for _, ev := range got.snapshot() {
		if ev.Kind == core.EventHTTPRequest && ev.State == "succeeded" {
			firstTerminal = ev
			break
		}
	}
	again, ok := RecordForHTTP(firstTerminal, urlForAudit, firstTerminal.StartedAt)
	if !ok {
		t.Fatal("终态事件应可映射")
	}
	if written, _ := recSvc.RecordOnce(again); written {
		t.Fatal("重复终态应被去重")
	}

	// 按 CorrID 查齐整条链：4 条记录、独立 RefID、尝试序号 1..4。
	recs, total, err := store.Query(Filter{Modules: []Module{ModuleAPI}, CorrIDs: []string{"cfg-chain-9"}}, QueryPage{Limit: 10})
	if err != nil || total != 4 || len(recs) != 4 {
		t.Fatalf("链对账不符: %d/%d %v", len(recs), total, err)
	}
	refIDs := map[string]bool{}
	attempts := map[int64]bool{}
	for _, rec := range recs {
		if rec.CorrID != "cfg-chain-9" {
			t.Fatalf("CorrID 不符: %+v", rec)
		}
		if refIDs[rec.RefID] {
			t.Fatalf("RefID 重复: %s", rec.RefID)
		}
		refIDs[rec.RefID] = true
		n := rec.Counts["attempt"]
		if n < 1 || n > 4 || attempts[n] {
			t.Fatalf("尝试序号缺失或重复: %v", rec.Counts)
		}
		attempts[n] = true
	}
	if !attempts[1] || !attempts[2] || !attempts[3] || !attempts[4] {
		t.Fatalf("尝试序号不全: %v", attempts)
	}
	// 冷重启读回一致。
	store.Close()
	reopened, err := Open(store.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	_, total2, err := reopened.Query(Filter{CorrIDs: []string{"cfg-chain-9"}}, QueryPage{Limit: 10})
	if err != nil || total2 != 4 {
		t.Fatalf("冷重启链读回不符: %d %v", total2, err)
	}
}

func splitTestAddr(t *testing.T, addr string) (string, int) {
	t.Helper()
	idx := strings.LastIndex(addr, ":")
	if idx < 0 {
		t.Fatal("地址缺端口")
	}
	port := 0
	for _, ch := range addr[idx+1:] {
		port = port*10 + int(ch-'0')
	}
	return addr[:idx], port
}

// waitProgress 等待指定传输的进度事件越过阈值。
func waitProgress(t *testing.T, got *chainEvents, id string, threshold int64) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		for _, ev := range got.snapshot() {
			if ev.Kind == core.EventSFTP && ev.ID == id {
				if p, ok := ev.Payload.(*ssh.TransferProgress); ok && p.Bytes > threshold {
					return
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("传输 %s 未越过 %d 字节", id, threshold)
}

func waitTaskTerminal(t *testing.T, mgr *ssh.TransferManager, taskID string, timeout time.Duration) ssh.TaskState {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		state, _, _ := mgr.TaskState(taskID)
		if state.Terminal() {
			return state
		}
		time.Sleep(10 * time.Millisecond)
	}
	state, _, _ := mgr.TaskState(taskID)
	t.Fatalf("任务 %s 未在期限内到达终态: %s", taskID, state)
	return ""
}

func TestSFTPServiceChainAuditReconciliation(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "pw-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	src := filepath.Join(root, "chain.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("S", 20<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	trust, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	host, port := splitTestAddr(t, srv.Addr())
	if err := trust.Confirm(host, port, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	mgr := ssh.NewTransferManager(trust, events)
	t.Cleanup(mgr.Close)
	got := &chainEvents{}
	got.subscribe(events)

	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	recSvc := NewService(store)

	localDir := t.TempDir()
	local := filepath.Join(localDir, "chain.bin")
	spec := ssh.NewTransferTaskSpec(core.NewAssetID(),
		core.Target{AssetID: core.NewAssetID(), Driver: core.DriverSFTP, Host: host, Port: port},
		"chain.bin", local, false)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	// 尝试 1：取消。
	id1, err := mgr.DownloadTask(octx(), spec, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitProgress(t, got, string(id1), 1<<20)
	mgr.Cancel(id1)
	if st := waitTaskTerminal(t, mgr, spec.TaskID, 15*time.Second); st != ssh.TaskCanceled {
		t.Fatalf("尝试 1 应取消: %s", st)
	}
	// 尝试 2：断线。
	id2, err := mgr.RetryTask(octx(), spec.TaskID, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitProgress(t, got, string(id2), 1<<20)
	srv.CloseConns()
	if st := waitTaskTerminal(t, mgr, spec.TaskID, 15*time.Second); st != ssh.TaskFailed {
		t.Fatalf("尝试 2 应断线失败: %s", st)
	}
	// 尝试 3：成功。
	if _, err := mgr.RetryTask(octx(), spec.TaskID, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitTaskTerminal(t, mgr, spec.TaskID, 60*time.Second); st != ssh.TaskSucceeded {
		t.Fatalf("尝试 3 应成功: %s", st)
	}

	// 现有映射写入全部终态（失败/取消由事件自带 CorrID/Attempt）。
	terminals := 0
	for _, ev := range got.snapshot() {
		if ev.Kind != core.EventSFTP {
			continue
		}
		switch ev.State {
		case "succeeded", "failed", "canceled":
			rec, ok := RecordForSFTP(ev, "ops@127.0.0.1:22 chain.bin", ev.StartedAt)
			if !ok {
				t.Fatalf("终态 %s/%s 未映射", ev.ID, ev.State)
			}
			written, err := recSvc.RecordOnce(rec)
			if err != nil || !written {
				t.Fatalf("记录 %s 失败: %v", ev.ID, err)
			}
			terminals++
		}
	}
	if terminals != 3 {
		t.Fatalf("SFTP 终态事件数 %d ≠ 3", terminals)
	}
	recs, total, err := store.Query(Filter{Modules: []Module{ModuleSFTP}, CorrIDs: []string{spec.TaskID}}, QueryPage{Limit: 10})
	if err != nil || total != 3 || len(recs) != 3 {
		t.Fatalf("SFTP 链对账不符: %d/%d %v", len(recs), total, err)
	}
	states := map[string]bool{}
	for _, rec := range recs {
		if rec.CorrID != spec.TaskID || rec.Counts["attempt"] < 1 || rec.Counts["attempt"] > 3 {
			t.Fatalf("SFTP 记录归属不符: %+v", rec)
		}
		states[rec.State] = true
	}
	if !states["canceled"] || !states["failed"] || !states["succeeded"] {
		t.Fatalf("链应覆盖取消/失败/成功: %v", states)
	}
}
