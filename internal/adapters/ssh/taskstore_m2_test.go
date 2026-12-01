package ssh

// G-SFTP-M2 · 提交边界、覆盖授权与中断判定回归。
// 冷重开判定的场景以"直接构造磁盘现场"的方式确定性复现（真实子进程
// 中断在 M4 用独立测试覆盖）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// m2Scene 描述一次中断现场：预备摘要 + 临时文件 + 目标布局。
type m2Scene struct {
	attemptID  string      // 尝试 TransferID（临时文件名携带，归属可证明）
	targetSpec core.Target // 冻结连接目标（重试拨号用；缺省占位）
	target     string      // 目标路径
	temp       string      // 临时文件路径（可为空 = 无临时）
	tempData   []byte      // 临时文件内容（用于写入与 SHA）
	targetNow  []byte      // 目标文件当前内容（nil = 不创建）
	phase      string      // 覆写阶段（默认 "commit-prepared"；G110-FIX）
}

// writeM2Scene 构造磁盘现场：登记任务 + 写 WAL（commit-prepared）+
// 落临时文件与目标文件。
func writeM2Scene(t *testing.T, dir string, sc m2Scene) {
	t.Helper()
	store, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	spec := NewTransferTaskSpec(core.NewAssetID(), sc.targetSpec, "r.bin", sc.target, false)
	if _, err := store.RegisterTask(spec, "h:22 r.bin"); err != nil {
		t.Fatal(err)
	}
	rec, err := store.LoadTask(spec.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	rec.Phase = "commit-prepared"
	if sc.phase != "" {
		rec.Phase = sc.phase
	}
	rec.PhaseXfer = sc.attemptID
	rec.TempPath = sc.temp
	sha := ""
	if sc.tempData != nil {
		sum := sha256.Sum256(sc.tempData)
		sha = hex.EncodeToString(sum[:])
	}
	rec.TempSHA256 = sha
	rec.TempBytes = int64(len(sc.tempData))
	rec.Attempts = append(rec.Attempts, storedAttempt{
		TransferID: sc.attemptID, Index: 1, State: TaskInFlight,
		StartedAt: time.Now(), TargetFingerprint: "",
	})
	rec.State = TaskInFlight
	if err := store.SaveTask(spec.TaskID, rec); err != nil {
		t.Fatal(err)
	}
	store.Close()
	if sc.tempData != nil && sc.temp != "" {
		if err := os.MkdirAll(filepath.Dir(sc.temp), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sc.temp, sc.tempData, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if sc.targetNow != nil {
		if err := os.MkdirAll(filepath.Dir(sc.target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sc.target, sc.targetNow, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// m2TrustFor 建立信任存储并确认回环服务指纹（重试拨号用）。
func m2TrustFor(t *testing.T, srv *testSSHServer) *sshcfg.Store {
	t.Helper()
	trust, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	host, port := splitAddr(srv.Addr())
	if err := trust.Confirm(host, port, "ssh-ed25519", srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	return trust
}

// m2RetrySrv 起一个带远端内容的回环服务并返回（供显式重试拨号）。
func m2RetrySrv(t *testing.T, content []byte) (*testSSHServer, string) {
	t.Helper()
	srv := newSSHServer(t, "ops", "pw-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "r.bin"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	return srv, root
}

// taskIDOfScene 读取场景登记的任务 ID（每场景恰一个任务；直接读
// JSON，避免与已打开的 store 锁冲突）。
func taskIDOfScene(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "tasks"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("场景应恰有一个任务记录: %d err=%v", len(entries), err)
	}
	name := entries[0].Name()
	if !strings.HasSuffix(name, ".json") {
		t.Fatalf("意外的任务记录: %s", name)
	}
	return strings.TrimSuffix(name, ".json")
}

func ctxBackground() context.Context { return context.Background() }

// TestM2InterruptedBeforePublish：预备完成、发布未执行（目标不存在）
// → 冷重开判定为中断：尝试失败、目标不存在、本尝试临时文件被清理、
// 无关临时文件保留；显式重试从头交付成功。
func TestM2InterruptedBeforePublish(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "int.bin")
	temp := filepath.Join(dir, strings.Replace(tempPatternFor("xfer-scene-1"), "*", "0001", 1))
	payload := strings.Repeat("I", 32<<10)
	// 无关写者的临时文件：不属于本尝试 → 不清理。
	unrelated := filepath.Join(dir, strings.Replace(tempPatternFor("xfer-other-9"), "*", "9999", 1))
	if err := os.WriteFile(unrelated, []byte("other-attempt"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, _, _, root := sftpFixture(t)
	trust := m2TrustFor(t, srv)
	if err := os.WriteFile(filepath.Join(root, "r.bin"), []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	writeTargetSpec := ftpTarget(srv)
	writeM2Scene(t, dir, m2Scene{
		attemptID:  "xfer-scene-1",
		targetSpec: writeTargetSpec,
		target:     target,
		temp:       temp,
		tempData:   []byte(payload),
	})
	_, m, err := reopenPersistent(t, dir, trust)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	spec, ok := m.TaskSpec(taskIDOfScene(t, dir))
	if !ok {
		t.Fatal("任务应可读")
	}
	state, _, lastErr := m.TaskState(spec.TaskID)
	if state != TaskFailed {
		t.Fatalf("中断应判定为失败: %s err=%v", state, lastErr)
	}
	if lastErr == nil || !strings.Contains(lastErr.Message, "进程中断") {
		t.Fatalf("中断提示缺失: %v", lastErr)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("未发布目标不应存在: %v", err)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Fatalf("本尝试临时文件应被清理: %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("无关临时文件不应被清理: %v", err)
	}
	// 显式重试：从头下载（真实回环交付新内容）。
	if _, err := m.RetryTask(ctxBackground(), spec.TaskID,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskSucceeded {
		t.Fatalf("重试应成功: %s", st)
	}
	sum := sha256.Sum256([]byte(payload))
	if sha256OfFile(t, target) != hex.EncodeToString(sum[:]) {
		t.Fatal("重试交付后目标 SHA256 应与远端一致")
	}
}

// TestM2PublishedWithoutTerminal：文件已发布但终态未登记（目标 SHA256
// 与预备摘要一致）→ 冷重开判定为已提交：补记成功终态，临时清理，
// 无需重试。
func TestM2PublishedWithoutTerminal(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "pub.bin")
	temp := filepath.Join(dir, strings.Replace(tempPatternFor("xfer-scene-2"), "*", "0001", 1))
	payload := []byte(strings.Repeat("P", 16<<10))
	writeM2Scene(t, dir, m2Scene{
		attemptID: "xfer-scene-2",
		target:    target,
		temp:      temp,
		tempData:  payload,
		targetNow: payload, // 已发布：目标内容与预备摘要一致
		phase:     "published",
	})
	_, m, err := reopenPersistent(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	spec, ok := m.TaskSpec(taskIDOfScene(t, dir))
	if !ok {
		t.Fatal("任务应可读")
	}
	state, attempts, _ := m.TaskState(spec.TaskID)
	if state != TaskSucceeded || attempts != 1 {
		t.Fatalf("已提交应补记成功: %s/%d", state, attempts)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Fatalf("本尝试临时文件应被清理: %v", err)
	}
	sum := sha256.Sum256(payload)
	if sha256OfFile(t, target) != hex.EncodeToString(sum[:]) {
		t.Fatal("目标 SHA256 应与预备摘要一致")
	}
}

// TestM2CommitStateUnknown：目标存在但内容与预备摘要不一致 → 提交状态
// 未知（保留目标与恢复材料，可显式重试）。
func TestM2CommitStateUnknown(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "unknown.bin")
	temp := filepath.Join(dir, strings.Replace(tempPatternFor("xfer-scene-3"), "*", "0001", 1))
	writeM2Scene(t, dir, m2Scene{
		attemptID: "xfer-scene-3",
		target:    target,
		temp:      temp,
		tempData:  []byte("prepared-payload"),
		targetNow: []byte("externally-replaced"),
	})
	_, m, err := reopenPersistent(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	spec, ok := m.TaskSpec(taskIDOfScene(t, dir))
	if !ok {
		t.Fatal("任务应可读")
	}
	state, _, lastErr := m.TaskState(spec.TaskID)
	if state != TaskCommitUnknown {
		t.Fatalf("证据矛盾应判定为提交状态未知: %s", state)
	}
	if lastErr == nil || !strings.Contains(lastErr.Message, "提交状态未知") {
		t.Fatalf("未知提示缺失: %v", lastErr)
	}
	// 目标与恢复材料保留。
	if data, _ := os.ReadFile(target); string(data) != "externally-replaced" {
		t.Fatal("目标被改动")
	}
	if _, err := os.Stat(temp); err != nil {
		t.Fatalf("临时恢复材料应保留: %v", err)
	}
}

// TestM2TargetChangedBetweenAttempts：重开后重试前目标内容已被外部
// 替换 → 既有授权入口处理（冲突拒绝，重新确认后重试成功）。
func TestM2TargetChangedBetweenAttempts(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "auth.bin")
	temp := filepath.Join(dir, strings.Replace(tempPatternFor("xfer-scene-4"), "*", "0001", 1))
	srv, _, _, root := sftpFixture(t)
	trust := m2TrustFor(t, srv)
	writeM2Scene(t, dir, m2Scene{
		attemptID:  "xfer-scene-4",
		targetSpec: ftpTarget(srv),
		target:     target,
		temp:       temp,
		tempData:   []byte("old-payload"),
	})
	if err := os.WriteFile(filepath.Join(root, "r.bin"), []byte("retry-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, m, err := reopenPersistent(t, dir, trust)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	spec, ok := m.TaskSpec(taskIDOfScene(t, dir))
	if !ok {
		t.Fatal("任务应可读")
	}
	// 冷重开判定：目标不存在 → 中断（未发布）。
	if st, _, _ := m.TaskState(spec.TaskID); st != TaskFailed {
		t.Fatalf("中断应判定为失败: %s", st)
	}
	// 外部创建目标（内容变化）。
	if err := os.WriteFile(target, []byte("external-new"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 直接重试：目标与授权指纹不一致 → 冲突拒绝（既有授权入口）。
	if _, err := m.RetryTask(ctxBackground(), spec.TaskID,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err == nil ||
		!core.IsKind(err, core.ErrState) {
		t.Fatalf("目标变化应冲突拒绝: %v", err)
	}
	// 重新确认覆盖授权后重试成功。
	if err := m.ReconfirmOverwrite(spec.TaskID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RetryTask(ctxBackground(), spec.TaskID,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskSucceeded {
		t.Fatalf("重新确认后重试应成功: %s", st)
	}
	if data, _ := os.ReadFile(target); string(data) != "retry-payload" {
		t.Fatal("重新确认后重试应完整替换")
	}
}
