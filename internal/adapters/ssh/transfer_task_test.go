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
	if stateA != TaskSucceeded || stateB != TaskSucceeded {
		t.Fatalf("同目标竞争双任务应都成功: %s / %s", stateA, stateB)
	}
	// 最终文件为完整内容之一（原子提交保证），SHA256 与源一致。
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
