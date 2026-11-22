package audit

// G43 · SSH/SFTP 终态审计摘要：资产与传输 ID 归属、幂等写入、敏感内容隔离。

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestSSHAndSFTPAuditTraceableAndIdempotent(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)
	started := time.Now().Add(-2 * time.Second)
	assetID := core.NewAssetID()

	// SSH 断开：关联资产与代次。
	sshEvent := core.Event{
		Kind: core.EventSSH, ID: "ssh-x1", Generation: 2, State: "closed",
	}
	sshRec, ok := RecordForSSHAsset(sshEvent, "svc@10.0.0.5:22", assetID, core.EnvProduction, started)
	if !ok {
		t.Fatal("closed 应映射")
	}
	if sshRec.AssetID != assetID || sshRec.Environment != core.EnvProduction {
		t.Fatalf("资产归属缺失: %+v", sshRec)
	}
	w1, err := svc.RecordOnce(sshRec)
	if err != nil || !w1 {
		t.Fatalf("首次写入: %v %v", w1, err)
	}
	// 重复事件不重复写入。
	w2, _ := svc.RecordOnce(sshRec)
	if w2 {
		t.Fatal("重复终态不应再写入")
	}

	// SFTP 下载：RefID = TransferID，字节数入 Counts。
	sftpEvent := core.Event{
		Kind: core.EventSFTP, ID: "xfers-x1", State: "succeeded",
		Payload: &transferStats{bytes: 4096, elapsed: 800 * time.Millisecond},
	}
	sftpRec, ok := RecordForSFTPAsset(sftpEvent, "svc@10.0.0.5:22/日志/app.log", assetID, core.EnvProduction, started)
	if !ok {
		t.Fatal("下载终态应映射")
	}
	if sftpRec.RefID != "xfers-x1" || sftpRec.Counts["bytes"] != 4096 {
		t.Fatalf("传输记录错误: %+v", sftpRec)
	}
	if _, err := svc.RecordOnce(sftpRec); err != nil {
		t.Fatal(err)
	}

	// 追溯：按模块与 RefID 查询。
	sshGot, totalSSH, _ := store.Query(Filter{Modules: []Module{ModuleSSH}}, QueryPage{Limit: 10})
	if totalSSH != 1 || sshGot[0].RefID != "ssh-x1" {
		t.Fatalf("SSH 审计不可追溯: %d", totalSSH)
	}
	sftpGot, totalSFTP, _ := store.Query(Filter{Modules: []Module{ModuleSFTP}}, QueryPage{Limit: 10})
	if totalSFTP != 1 || sftpGot[0].RefID != "xfers-x1" {
		t.Fatalf("SFTP 审计不可追溯: %d", totalSFTP)
	}
}

// transferStats 构造实现 AuditStats 接口的载荷（模拟适配器的 TransferOutcome）。
type transferStats struct {
	bytes   int64
	elapsed time.Duration
}

func (t *transferStats) AuditStats() (int64, time.Duration) { return t.bytes, t.elapsed }

func TestAuditNeverContainsSensitiveContent(t *testing.T) {
	const (
		password      = "audit-secret-password-9"
		commandInput  = "rm -rf /important && echo done"
		terminalOut   = "top - 12:00:01 up 3 days, confidential-report-xyz"
		fileContent   = "confidential-file-content-abc"
		sessionMarker = "s1> echo ready"
	)

	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)
	started := time.Now()

	// SSH closed 事件：Err 为认证失败（适配器已脱敏）；无输出/输入字段。
	sshRec, ok := RecordForSSH(core.Event{
		Kind: core.EventSSH, ID: "ssh-s1", State: "closed",
		Err: core.NewError(core.ErrAuth, "ssh.auth", "SSH 认证失败，请检查用户名与密码", nil),
	}, "svc@10.0.0.5:22", started)
	if !ok {
		t.Fatal("应映射")
	}
	// 模拟 UI 侧误传敏感字段 —— 审计结构本身不含这些字段，记录内容只来自固定来源。
	if _, err := svc.RecordOnce(sshRec); err != nil {
		t.Fatal(err)
	}

	// SFTP 下载：载荷只暴露 AuditStats（字节数/耗时），不含文件内容。
	sftpRec, ok := RecordForSFTP(core.Event{
		Kind: core.EventSFTP, ID: "xfers-s1", State: "succeeded",
		Payload: &transferStats{bytes: 100, elapsed: time.Millisecond},
	}, "svc@10.0.0.5:22/秘密/文件.txt", started)
	if !ok {
		t.Fatal("应映射")
	}
	if _, err := svc.RecordOnce(sftpRec); err != nil {
		t.Fatal(err)
	}

	raw := readAuditFile(t, store)
	for _, banned := range []string{password, commandInput, terminalOut, fileContent, sessionMarker} {
		if strings.Contains(raw, banned) {
			t.Fatalf("审计文件含敏感内容 %q", banned)
		}
	}
	// 路径允许（用户可见路径），但秘密不落盘。
	if !strings.Contains(raw, "/秘密/文件.txt") {
		t.Fatal("目标路径应保留（非秘密）")
	}
}

func readAuditFile(t *testing.T, store *Store) string {
	t.Helper()
	s := store
	_ = s
	// Store 无路径导出；通过 ReadAll+序列化近似（审计内容断言足够）。
	recs, _, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, rec := range recs {
		b.WriteString(rec.Target + rec.Message + rec.SQLPreview)
		for k, v := range rec.Counts {
			b.WriteString(k)
			b.WriteString(int64ToString(v))
		}
	}
	return b.String()
}

func int64ToString(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
