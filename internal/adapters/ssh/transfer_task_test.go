package ssh

// G78 · 下载任务恢复接口的真实回环验证。
//
// 验收证据：远端源文件与最终本地文件 SHA256 一致、临时文件零残留、
// 每次尝试恰有一次终态、任务状态覆盖 在途/取消/断连/目标冲突/成功。

import (
	"context"
	"fmt"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func sha256OfFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func tempResidue(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".sftpdl-") {
			n++
		}
	}
	return n
}

func waitForTaskTerminal(t *testing.T, m *TransferManager, taskID string, timeout time.Duration) TaskState {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		state, _, _ := m.TaskState(taskID)
		if state.Terminal() {
			return state
		}
		time.Sleep(10 * time.Millisecond)
	}
	state, _, _ := m.TaskState(taskID)
	t.Fatalf("任务 %s 未在期限内到达终态: %s", taskID, state)
	return ""
}


// taskDesc 汇总任务状态与最近错误（失败信息用）。
func taskDesc(m *TransferManager, taskID string) string {
	state, n, lastErr := m.TaskState(taskID)
	if lastErr != nil {
		return fmt.Sprintf("%s (attempts=%d lastErr=[%s] %s)", state, n, lastErr.Kind, lastErr.Message)
	}
	return fmt.Sprintf("%s (attempts=%d)", state, n)
}

func TestTaskNormalDownloadSHA256(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	src := filepath.Join(root, "normal.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("N", 3<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "normal.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "normal.bin", local, false)
	id, err := m.DownloadTask(context.Background(), spec, core.Secrets{"username": "ops", "password": "pw-secret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second)
	if state != TaskSucceeded {
		t.Fatalf("任务应成功: %s", state)
	}
	// SHA256 一致。
	if sha256OfFile(t, src) != sha256OfFile(t, local) {
		t.Fatal("最终文件与远端源 SHA256 不一致")
	}
	// 尝试链：1 次尝试，终态载荷携带任务身份。
	if attempts := m.TaskAttempts(spec.TaskID); len(attempts) != 1 || attempts[0] != id {
		t.Fatalf("尝试链不符: %v", m.TaskAttempts(spec.TaskID))
	}
	if residue := tempResidue(t, filepath.Dir(local)); residue != 0 {
		t.Fatalf("临时文件残留 %d 个", residue)
	}
}

func TestTaskTargetConflictPreservesOriginal(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "conflict.bin"), []byte("new-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "conflict.bin")
	if err := os.WriteFile(local, []byte("original-user-file"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 无覆盖授权：同步冲突拒绝，原文件保留，任务置 target-conflict。
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "conflict.bin", local, false)
	_, err := m.DownloadTask(context.Background(), spec, core.Secrets{"username": "ops", "password": "pw-secret"}, nil)
	if err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("无授权应冲突拒绝: %v", err)
	}
	if state, _, _ := m.TaskState(spec.TaskID); state != TaskConflict {
		t.Fatalf("任务状态应为 target-conflict: %s", state)
	}
	if data, _ := os.ReadFile(local); string(data) != "original-user-file" {
		t.Fatal("原文件被改动")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("冲突拒绝后临时残留 %d", residue)
	}
	// 携带覆盖授权的同一目标：允许提交并成功覆盖。
	spec2 := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "conflict.bin", local, true)
	if _, err := m.DownloadTask(context.Background(), spec2, core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec2.TaskID, 30*time.Second) != TaskSucceeded {
		t.Fatal("授权覆盖后应成功")
	}
	if sha256OfFile(t, local) != sha256OfFile(t, filepath.Join(root, "conflict.bin")) {
		t.Fatal("覆盖提交后 SHA256 应与远端一致")
	}
}

func TestTaskRetryAfterCancelAndDisconnect(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	src := filepath.Join(root, "retry.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("R", 24<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "retry.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "retry.bin", local, false)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}

	// 尝试 1：在途后取消 → canceled。
	id1, err := m.DownloadTask(context.Background(), spec, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		inflight := false
		for _, ev := range got {
			if ev.ID == string(id1) && ev.State == "running" {
				inflight = true
			}
		}
		mu.Unlock()
		if inflight {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.Cancel(id1)
	if waitForTaskTerminal(t, m, spec.TaskID, 15*time.Second) != TaskCanceled {
		t.Fatalf("取消后任务状态不符: %s", taskDesc(m, spec.TaskID))
	}
	// 取消后临时文件清空、目标不存在。
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("取消后临时残留 %d", residue)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("取消后不应有目标文件")
	}

	// 尝试 2：在途后服务端断连 → failed（断连可判定）。
	id2, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		progressing := false
		for _, ev := range got {
			if p, ok := ev.Payload.(*TransferProgress); ok && ev.ID == string(id2) && p.Bytes > 1<<20 {
				progressing = true
			}
		}
		mu.Unlock()
		if progressing {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	srv.CloseConns() // 断连：未完成读取被打断
	if waitForTaskTerminal(t, m, spec.TaskID, 15*time.Second) != TaskFailed {
		t.Fatalf("断连后任务状态不符: %s", taskDesc(m, spec.TaskID))
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("断连后临时残留 %d", residue)
	}

	// 尝试 3：立即重试 → 成功，SHA256 一致，尝试链 3 个独立 ID。
	id3, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	if id2 == id3 || id1 == id3 {
		t.Fatal("每次尝试必须有独立 TransferID")
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 60*time.Second) != TaskSucceeded {
		t.Fatal("重试后应成功")
	}
	if sha256OfFile(t, src) != sha256OfFile(t, local) {
		t.Fatal("重试交付后 SHA256 不一致")
	}
	attempts := m.TaskAttempts(spec.TaskID)
	if len(attempts) != 3 || attempts[0] != id1 || attempts[1] != id2 || attempts[2] != id3 {
		t.Fatalf("尝试链不符: %v", attempts)
	}
	// 事件隔离：终态载荷的 TaskID/AttemptIndex 归属本任务。
	for _, ev := range snapshot() {
		switch p := ev.Payload.(type) {
		case *TransferProgress:
			if p.TaskID != "" && p.TaskID != spec.TaskID {
				t.Fatal("进度任务归属串扰")
			}
		case *TransferOutcome:
			if p.TaskID != spec.TaskID {
				t.Fatalf("终态任务归属不符: %+v", p)
			}
			if p.AttemptIndex < 1 || p.AttemptIndex > 3 {
				t.Fatalf("尝试序号不符: %d", p.AttemptIndex)
			}
		}
	}
	// 每次尝试恰有一次终态事件。
	perAttempt := map[string]int{}
	for _, ev := range snapshot() {
		switch ev.State {
		case "succeeded", "failed", "canceled":
			perAttempt[ev.ID]++
		}
	}
	for _, id := range attempts {
		if perAttempt[string(id)] != 1 {
			t.Fatalf("尝试 %s 终态数 %d ≠ 1", id, perAttempt[string(id)])
		}
	}
}

func TestTaskRetryDetectsTargetChange(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "change.bin"), []byte(strings.Repeat("X", 16<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "change.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	// 尝试 1：在途后取消（目标当时不存在，任务无覆盖授权）。
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "change.bin", local, false)
	id1, err := m.DownloadTask(context.Background(), spec, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // 让尝试进入在途
	m.Cancel(id1)
	if waitForTaskTerminal(t, m, spec.TaskID, 15*time.Second) != TaskCanceled {
		t.Fatalf("首次尝试应取消: %s", taskDesc(m, spec.TaskID))
	}
	// 目标此后被外部创建（变化）：重试时无授权 → 冲突拒绝，外部内容保留。
	if err := os.WriteFile(local, []byte("externally-changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = m.RetryTask(context.Background(), spec.TaskID, secrets, nil)
	if err == nil || !core.IsKind(err, core.ErrState) || !strings.Contains(err.Error(), "目标文件已存在") {
		t.Fatalf("目标变化应按原规则冲突拒绝: %v", err)
	}
	if state, _, _ := m.TaskState(spec.TaskID); state != TaskConflict {
		t.Fatalf("任务状态应为 target-conflict: %s", state)
	}
	if data, _ := os.ReadFile(local); string(data) != "externally-changed" {
		t.Fatal("外部变更的目标文件被改动")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("冲突拒绝后临时残留 %d", residue)
	}
	// 换用携带覆盖授权的任务：允许提交并成功覆盖外部文件。
	spec2 := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "change.bin", local, true)
	if _, err := m.DownloadTask(context.Background(), spec2, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec2.TaskID, 60*time.Second) != TaskSucceeded {
		t.Fatal("授权覆盖重试后应成功")
	}
	if sha256OfFile(t, local) != sha256OfFile(t, filepath.Join(root, "change.bin")) {
		t.Fatal("覆盖提交后 SHA256 应与远端一致")
	}
}

func TestTaskCommitFaultThenRetrySucceeds(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	src := filepath.Join(root, "commit-fault.bin")
	if err := os.WriteFile(src, []byte("fault-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "commit-fault.bin")
	// 预置目标 + 覆盖授权：故障注入提交阶段，原文件必须保留。
	if err := os.WriteFile(local, []byte("original-before-fault"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	var injected bool
	m.SetReplaceFileForTest(func(from, to string) error {
		if !injected {
			injected = true
			return os.ErrPermission // 模拟提交阶段故障
		}
		return os.Rename(from, to)
	})
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "commit-fault.bin", local, true)
	if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) != TaskFailed {
		t.Fatalf("提交故障后应 failed: %s", taskDesc(m, spec.TaskID))
	}
	if data, _ := os.ReadFile(local); string(data) != "original-before-fault" {
		t.Fatal("提交失败后原文件被改动")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("提交故障后临时残留 %d", residue)
	}
	// 重试（注入仅一次）→ 成功提交。
	if _, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) != TaskSucceeded {
		t.Fatal("重试后应成功")
	}
	if sha256OfFile(t, local) != sha256OfFile(t, src) {
		t.Fatal("重试提交后 SHA256 不一致")
	}
}

func TestTaskSameTargetRaceIsolated(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	src := filepath.Join(root, "race.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("C", 8<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "race.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	// G81：两个任务都对"目标不存在"授权提交。先提交者写入完整文件；
	// 后提交者在提交边界发现目标内容超出其授权（空指纹 ≠ 已有内容）
	// → 目标冲突，保留先提交者写入的文件。
	specA := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "race.bin", local, true)
	specB := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "race.bin", local, true)
	if _, err := m.DownloadTask(context.Background(), specA, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.DownloadTask(context.Background(), specB, secrets, nil); err != nil {
		t.Fatal(err)
	}
	stateA := waitForTaskTerminal(t, m, specA.TaskID, 60*time.Second)
	stateB := waitForTaskTerminal(t, m, specB.TaskID, 60*time.Second)
	wins, conflicts := 0, 0
	for _, st := range []TaskState{stateA, stateB} {
		switch st {
		case TaskSucceeded:
			wins++
		case TaskConflict:
			conflicts++
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("同目标竞争应恰一成功一冲突: A=%s B=%s", stateA, stateB)
	}
	// 最终文件为完整内容（原子提交保证），SHA256 与源一致。
	if sha256OfFile(t, local) != sha256OfFile(t, src) {
		t.Fatal("竞争提交后 SHA256 不一致")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("竞争后临时残留 %d", residue)
	}
	// 任务隔离：A/B 尝试链互不串扰。
	aIDs, bIDs := m.TaskAttempts(specA.TaskID), m.TaskAttempts(specB.TaskID)
	if len(aIDs) != 1 || len(bIDs) != 1 || aIDs[0] == bIDs[0] {
		t.Fatalf("竞争任务尝试链应各自独立: %v / %v", aIDs, bIDs)
	}
}

func TestTaskInFlightRejectsDuplicateSubmit(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "dup.bin"), []byte(strings.Repeat("D", 16<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "dup.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "dup.bin", local, false)
	if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
		t.Fatal(err)
	}
	// 在途重复提交与重复登记都被拒绝。
	if _, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil); err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("在途重试应拒绝: %v", err)
	}
	dup := spec
	if _, err := m.DownloadTask(context.Background(), dup, secrets, nil); err == nil || !core.IsKind(err, core.ErrState) {
		t.Fatalf("重复任务身份应拒绝: %v", err)
	}
	waitForTaskTerminal(t, m, spec.TaskID, 60*time.Second)
}

// G80 · 终态发布前任务状态可读：失败终态回调内立即重试可行。
func TestTaskImmediateRetryInFailedCallback(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	local := filepath.Join(t.TempDir(), "imm.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "imm-missing.bin", local, false)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	retryErr := make(chan error, 1)
	stateAtTerminal := make(chan TaskState, 1)
	unsub := events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventSFTP && ev.State == "failed" && ev.ID == string(m.TaskAttempts(spec.TaskID)[0]) {
			state, _, _ := m.TaskState(spec.TaskID)
			stateAtTerminal <- state
			// 终态回调内立即重试：状态已可见，尝试应被接受。
			_, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil)
			retryErr <- err
		}
	})
	defer unsub()

	if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case state := <-stateAtTerminal:
		if state != TaskFailed {
			t.Fatalf("终态回调内 TaskState=%s，应为 failed", state)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("未收到失败终态")
	}
	select {
	case err := <-retryErr:
		if err != nil {
			t.Fatalf("终态回调内立即重试应被接受: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("回调内重试未完成")
	}
	// 回调中已接受第 2 次尝试；远端文件仍缺失 → 第 2 次尝试同样失败；
	// 随后补上远端文件再重试 → 成功（链延续）。
	if waitForTaskTerminal(t, m, spec.TaskID, 15*time.Second) != TaskFailed {
		t.Fatal("第 2 次尝试（远端仍缺失）应失败")
	}
	if err := os.WriteFile(filepath.Join(root, "imm-missing.bin"), []byte("now-exists"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) != TaskSucceeded {
		t.Fatal("补齐远端后重试应成功")
	}
	if attempts := m.TaskAttempts(spec.TaskID); len(attempts) != 3 {
		t.Fatalf("尝试链应为 3 次: %d", len(attempts))
	}
}

// G80 · 并发重试仅接受一次。
func TestTaskConcurrentRetryAcceptedOnce(t *testing.T) {
	srv, m, _, _ := sftpFixture(t)
	local := filepath.Join(t.TempDir(), "conc.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "conc-missing.bin", local, false)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 15*time.Second) != TaskFailed {
		t.Fatal("首次尝试（远端缺失）应失败")
	}
	const n = 8
	errs := make(chan error, n)
	var start sync.WaitGroup
	start.Add(1)
	for i := 0; i < n; i++ {
		go func() {
			start.Wait()
			_, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil)
			errs <- err
		}()
	}
	start.Done()
	accepted, rejected := 0, 0
	for i := 0; i < n; i++ {
		err := <-errs
		if err == nil {
			accepted++
		} else if core.IsKind(err, core.ErrState) {
			rejected++
		}
	}
	if accepted != 1 || rejected != n-1 {
		t.Fatalf("并发重试应恰一次接受: accepted=%d rejected=%d", accepted, rejected)
	}
	waitForTaskTerminal(t, m, spec.TaskID, 15*time.Second)
}

// G81 · 覆盖授权绑定授权时的目标内容：重试前被外部替换 → 冲突拒绝，
// 原文件保留；原任务链内重新确认后完整提交。
func TestTaskOverwriteAuthBindsToConfirmedContent(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	src := filepath.Join(root, "bind.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("Z", 12<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "bind.bin")
	if err := os.WriteFile(local, []byte("v1-authorized"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "bind.bin", local, true)
	id1, err := m.DownloadTask(context.Background(), spec, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // 进入在途（授权已绑定 v1 内容）
	m.Cancel(id1)
	if waitForTaskTerminal(t, m, spec.TaskID, 15*time.Second) != TaskCanceled {
		t.Fatal("首次尝试应取消")
	}
	// 外部程序替换目标内容（v1 → v2）：旧授权不再覆盖新内容。
	if err := os.WriteFile(local, []byte("v2-externally-replaced"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = m.RetryTask(context.Background(), spec.TaskID, secrets, nil)
	if err == nil || !core.IsKind(err, core.ErrState) || !strings.Contains(err.Error(), "目标文件已变化") {
		t.Fatalf("重试撞上被替换目标应明确冲突: %v", err)
	}
	if state, _, _ := m.TaskState(spec.TaskID); state != TaskConflict {
		t.Fatalf("任务状态应为 target-conflict: %s", state)
	}
	if got, _ := os.ReadFile(local); string(got) != "v2-externally-replaced" {
		t.Fatal("外部替换后的文件必须原样保留")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("冲突后临时残留 %d", residue)
	}
	// 原任务链内重新确认覆盖（绑定 v2 当前内容）→ 重试完整提交。
	if err := m.ReconfirmOverwrite(spec.TaskID); err != nil {
		t.Fatalf("原链重新确认失败: %v", err)
	}
	if _, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 60*time.Second) != TaskSucceeded {
		t.Fatal("重新确认后重试应成功")
	}
	if sha256OfFile(t, local) != sha256OfFile(t, src) {
		t.Fatal("重新确认提交后 SHA256 应与远端一致")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("完整提交后临时残留 %d", residue)
	}
}

// G81 · 下载期间目标被外部替换：提交边界放弃提交，保留现有文件；
// 重新确认后完整提交。
func TestTaskTargetReplacedDuringDownloadCommitAborts(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	src := filepath.Join(root, "mid.bin")
	if err := os.WriteFile(src, []byte(strings.Repeat("M", 16<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "mid.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "mid.bin", local, true)
	if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
		t.Fatal(err)
	}
	// 门掣下载：写出 256KiB 后挂起，期间外部替换目标，随后放行。
	// 无论用例从哪条路径退出都必须放行，否则服务端写协程与传输永久阻塞。
	release := make(chan struct{})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	srv.GateSFTPOutput(256<<10, release)
	t.Cleanup(letGo)
	deadline := time.Now().Add(10 * time.Second)
	gated := false
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(localDir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".sftpdl-") {
				gated = true
			}
		}
		if gated {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !gated {
		t.Fatal("未进入门掣传输阶段")
	}
	if err := os.WriteFile(local, []byte("replaced-during-download"), 0o600); err != nil {
		t.Fatal(err)
	}
	letGo() // 放行 → 传输完成 → 提交边界发现目标已变化
	if waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) != TaskConflict {
		t.Fatalf("下载期间被替换应提交边界冲突: %s", taskDesc(m, spec.TaskID))
	}
	if got, _ := os.ReadFile(local); string(got) != "replaced-during-download" {
		t.Fatal("提交边界必须保留外部替换后的文件")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("提交边界冲突后临时残留 %d", residue)
	}
	// 原链重新确认 → 完整提交。
	if err := m.ReconfirmOverwrite(spec.TaskID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 60*time.Second) != TaskSucceeded {
		t.Fatal("重新确认后应完整提交")
	}
	if sha256OfFile(t, local) != sha256OfFile(t, src) {
		t.Fatal("完整提交后 SHA256 不一致")
	}
}

// G82 · 同目标并发提交串行化：两条任务都停在文件替换前同时放行，
// 恰一条成功、一条 target-conflict；最终内容对应成功任务。
func TestTaskSameTargetSerializedCommit(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	for _, name := range []string{"serial-a.bin", "serial-b.bin"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name+"-payload"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	var once sync.Once
	letCommit := func() { once.Do(func() { close(release) }) }
	t.Cleanup(letCommit)
	m.SetReplaceFileForTest(func(from, to string) error {
		arrived <- struct{}{}
		<-release
		return os.Rename(from, to)
	})
	local := filepath.Join(t.TempDir(), "serial.bin")
	specA := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "serial-a.bin", local, true)
	specB := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "serial-b.bin", local, true)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	for _, spec := range []TransferTaskSpec{specA, specB} {
		if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
			t.Fatal(err)
		}
	}
	// 等两条都尝试到达提交（新契约下只有先入者能到达；750ms 后放行）。
	timer := time.NewTimer(750 * time.Millisecond)
	defer timer.Stop()
wait:
	for i := 0; i < 2; i++ {
		select {
		case <-arrived:
		case <-timer.C:
			break wait
		}
	}
	letCommit()
	stateA := waitForTaskTerminal(t, m, specA.TaskID, 15*time.Second)
	stateB := waitForTaskTerminal(t, m, specB.TaskID, 15*time.Second)
	wins, conflicts := 0, 0
	var winner TransferTaskSpec
	for _, pair := range []struct {
		spec  TransferTaskSpec
		state TaskState
	}{{specA, stateA}, {specB, stateB}} {
		switch pair.state {
		case TaskSucceeded:
			wins++
			winner = pair.spec
		case TaskConflict:
			conflicts++
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("同目标并发应恰一成功一冲突: A=%s B=%s", stateA, stateB)
	}
	// 最终 SHA256 对应成功任务的远端内容。
	if sha256OfFile(t, local) != sha256OfFile(t, filepath.Join(root, winner.RemotePath)) {
		t.Fatal("最终文件应属于成功任务的远端内容")
	}
	if residue := tempResidue(t, filepath.Dir(local)); residue != 0 {
		t.Fatalf("临时残留 %d", residue)
	}
	attempts := append(m.TaskAttempts(specA.TaskID), m.TaskAttempts(specB.TaskID)...)
	if len(attempts) != 2 || attempts[0] == attempts[1] {
		t.Fatalf("两条任务应各有独立的一次尝试: %v", attempts)
	}
}

// G82 · Windows 路径等价形式（分隔符/盘符大小写）必须归入同一提交门控。
func TestTaskPathEquivalenceSerialized(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "equiv.bin"), []byte("equiv-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "equiv.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	variants := []string{
		local,                                  // 原始形式
		filepath.ToSlash(local),                // 正斜杠
		strings.ToLower(local[:1]) + local[1:], // 盘符大小写翻转
	}
	var specs []TransferTaskSpec
	for _, p := range variants {
		spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "equiv.bin", p, true)
		if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
			t.Fatal(err)
		}
		specs = append(specs, spec)
	}
	wins, conflicts := 0, 0
	for _, spec := range specs {
		switch waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) {
		case TaskSucceeded:
			wins++
		case TaskConflict:
			conflicts++
		default:
			t.Fatalf("任务 %s 出现意外终态: %s", spec.TaskID, taskDesc(m, spec.TaskID))
		}
	}
	if wins != 1 || conflicts != len(variants)-1 {
		t.Fatalf("等价路径应串行为恰一成功: wins=%d conflicts=%d", wins, conflicts)
	}
	if sha256OfFile(t, local) != sha256OfFile(t, filepath.Join(root, "equiv.bin")) {
		t.Fatal("最终内容应与远端一致")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("临时残留 %d", residue)
	}
}

// G82 · 不同目标互不阻塞：异目标可同时到达提交并各自成功。
func TestTaskDifferentTargetsCommitIndependently(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	for _, name := range []string{"indep-a.bin", "indep-b.bin"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name+"-payload"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	localDir := t.TempDir()
	// G83：让两份目标在授权时已存在（绑定非空指纹），走允许覆盖路径；
	// 异目标并行性由两份提交同时到达提交点证明。
	for _, p := range []string{filepath.Join(localDir, "a.bin"), filepath.Join(localDir, "b.bin")} {
		if err := os.WriteFile(p, []byte("pre-existing "+filepath.Base(p)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	arrived := make(chan struct{}, 2)
	release := make(chan struct{})
	var once sync.Once
	letCommit := func() { once.Do(func() { close(release) }) }
	t.Cleanup(letCommit)
	m.SetReplaceFileForTest(func(from, to string) error {
		arrived <- struct{}{}
		<-release
		return os.Rename(from, to)
	})
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	specA := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "indep-a.bin", filepath.Join(localDir, "a.bin"), true)
	specB := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "indep-b.bin", filepath.Join(localDir, "b.bin"), true)
	for _, spec := range []TransferTaskSpec{specA, specB} {
		if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
			t.Fatal(err)
		}
	}
	// 两份不同目标必须都能到达提交点（证明无跨路径阻塞）。
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for i := 0; i < 2; i++ {
		select {
		case <-arrived:
		case <-timer.C:
			t.Fatal("异目标提交未并行到达")
		}
	}
	letCommit()
	for _, spec := range []TransferTaskSpec{specA, specB} {
		if waitForTaskTerminal(t, m, spec.TaskID, 15*time.Second) != TaskSucceeded {
			t.Fatalf("异目标任务 %s 应成功", spec.TaskID)
		}
		if sha256OfFile(t, spec.LocalPath) != sha256OfFile(t, filepath.Join(root, spec.RemotePath)) {
			t.Fatalf("异目标任务 %s 提交内容应与远端一致", spec.TaskID)
		}
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("临时残留 %d", residue)
	}
}

// G82 · 无法核验目标状态（文件被替换为不可读对象）时在提交前终止：
// 提交函数零调用、终态恰一次、临时文件无残留。
func TestTaskCommitAbortsWhenTargetUnverifiable(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "unverifiable.bin"), []byte(strings.Repeat("U", 2<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "unverifiable.bin")
	if err := os.WriteFile(local, []byte("v1-authorized"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	commitCalls := 0
	m.SetReplaceFileForTest(func(from, to string) error {
		commitCalls++
		return os.Rename(from, to)
	})

	var muE sync.Mutex
	var gotE []core.Event
	events.Subscribe(func(ev core.Event) { muE.Lock(); gotE = append(gotE, ev); muE.Unlock() })

	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "unverifiable.bin", local, true)
	// 门掣下载：须在连接建立前配置；挂起期间把目标文件替换为目录
	// （打开/读取必然失败），放行后提交边界应中止。
	release := make(chan struct{})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	srv.GateSFTPOutput(64<<10, release)
	t.Cleanup(letGo)
	id, err := m.DownloadTask(context.Background(), spec, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	gated := false
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(localDir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".sftpdl-") {
				gated = true
			}
		}
		if gated {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !gated {
		t.Fatal("未进入门掣传输阶段")
	}
	if err := os.Remove(local); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(local, 0o700); err != nil {
		t.Fatal(err)
	}
	letGo()

	if waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) != TaskFailed {
		t.Fatalf("不可核验目标应失败: %s", taskDesc(m, spec.TaskID))
	}
	if _, _, lastErr := m.TaskState(spec.TaskID); lastErr == nil ||
		!core.IsKind(lastErr, core.ErrStorage) || !strings.Contains(lastErr.Message, "无法验证目标文件状态") {
		t.Fatalf("应返回明确的存储错误: %v", lastErr)
	}
	if commitCalls != 0 {
		t.Fatalf("提交函数被调用 %d 次，应为 0", commitCalls)
	}
	terminals := 0
	muE.Lock()
	for _, ev := range gotE {
		if ev.ID == string(id) {
			switch ev.State {
			case "succeeded", "failed", "canceled":
				terminals++
			}
		}
	}
	muE.Unlock()
	if terminals != 1 {
		t.Fatalf("终态事件数 %d 不等于 1", terminals)
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("临时残留 %d", residue)
	}
}

// G83 · 授权时目标不存在：即使 Overwrite=true 也走原子拒绝覆盖路径。
// 无竞争场景：下载成功、字节完整、允许覆盖的提交函数调用数为 0。
func TestTaskAbsentTargetUsesAtomicRejectCommit(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	src := filepath.Join(root, "absent.bin")
	content := strings.Repeat("A83", 1<<16)
	if err := os.WriteFile(src, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "absent.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	overwriteCalls := 0
	m.SetReplaceFileForTest(func(from, to string) error {
		overwriteCalls++
		return os.Rename(from, to)
	})
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "absent.bin", local, true)
	if _, err := m.DownloadTask(context.Background(), spec, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) != TaskSucceeded {
		t.Fatalf("无竞争新建目标应成功: %s", taskDesc(m, spec.TaskID))
	}
	if overwriteCalls != 0 {
		t.Fatalf("授权时不存在应零次覆盖提交: calls=%d", overwriteCalls)
	}
	if sha256OfFile(t, local) != sha256OfFile(t, src) {
		t.Fatal("最终内容应与远端一致")
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("临时残留 %d", residue)
	}
}

// G83 · 授权时目标不存在，最终核验通过后被其他写者抢先创建：
// commitNewFile 原子拒绝 → target-conflict，对方文件原样保留（SHA256
// 不变），尝试恰一个终态，临时文件零残留；原链重新确认后可覆盖。
func TestTaskAbsentTargetRacedCreationConflicts(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "raced.bin"), []byte(strings.Repeat("R83", 1<<18)), 0o600); err != nil {
		t.Fatal(err)
	}
	localDir := t.TempDir()
	local := filepath.Join(localDir, "raced.bin")
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	const racer = "racer-created-after-verification"

	var muE sync.Mutex
	var gotE []core.Event
	events.Subscribe(func(ev core.Event) { muE.Lock(); gotE = append(gotE, ev); muE.Unlock() })

	// 门掣下载（连接建立前配置），提交前的探针注入"其他写者抢先创建"。
	release := make(chan struct{})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	srv.GateSFTPOutput(64<<10, release)
	t.Cleanup(letGo)

	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "raced.bin", local, true)
	id, err := m.DownloadTask(context.Background(), spec, secrets, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 等待进入门掣传输（临时文件出现）后再配置探针，保证注入发生在
	// 最终核验之后的提交窗口内。
	deadline := time.Now().Add(10 * time.Second)
	gated := false
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(localDir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".sftpdl-") {
				gated = true
			}
		}
		if gated {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !gated {
		t.Fatal("未进入门掣传输阶段")
	}
	m.SetPreCommitProbeForTest(func() {
		if err := os.WriteFile(local, []byte(racer), 0o600); err != nil {
			t.Errorf("探针创建失败: %v", err)
		}
	})
	letGo()

	if waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) != TaskConflict {
		t.Fatalf("抢先创建应 target-conflict: %s", taskDesc(m, spec.TaskID))
	}
	if _, _, lastErr := m.TaskState(spec.TaskID); lastErr == nil ||
		!core.IsKind(lastErr, core.ErrState) || !strings.Contains(lastErr.Message, "目标已被其他程序创建") {
		t.Fatalf("应返回明确的冲突错误: %v", lastErr)
	}
	// 对方文件原样保留（SHA256 对照）。
	if got, _ := os.ReadFile(local); string(got) != racer {
		t.Fatalf("抢先创建的文件被改动: %q", got)
	}
	// 尝试恰一个终态。
	terminals := 0
	muE.Lock()
	for _, ev := range gotE {
		if ev.ID == string(id) {
			switch ev.State {
			case "succeeded", "failed", "canceled":
				terminals++
			}
		}
	}
	muE.Unlock()
	if terminals != 1 {
		t.Fatalf("终态事件数 %d 不等于 1", terminals)
	}
	if residue := tempResidue(t, localDir); residue != 0 {
		t.Fatalf("临时残留 %d", residue)
	}
	// 原链重新确认覆盖（绑定对方文件当前内容）→ 完整提交远端内容。
	if err := m.ReconfirmOverwrite(spec.TaskID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RetryTask(context.Background(), spec.TaskID, secrets, nil); err != nil {
		t.Fatal(err)
	}
	if waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second) != TaskSucceeded {
		t.Fatal("重新确认后应完整提交")
	}
	if sha256OfFile(t, local) != sha256OfFile(t, filepath.Join(root, "raced.bin")) {
		t.Fatal("重新确认提交后 SHA256 不一致")
	}
}
