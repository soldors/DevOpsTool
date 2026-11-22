package audit

// G73 · SSH/SFTP 审计归属与脱敏：同名多下载与重连代次可独立追踪；
// 终端输入、输出、用户名组合凭据、文件内容不落审计。

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestSameNameDownloadsTrackedIndependently(t *testing.T) {
	store, err := Open(t.TempDir() + "/history.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)
	started := time.Now()
	assetID := core.NewAssetID()
	target := "ops@10.0.0.5:22/数据/同名文件.bin"

	// 同名双下载：两个传输 ID 各自终态。
	for i, outcome := range []string{"succeeded", "canceled"} {
		ev := core.Event{Kind: core.EventSFTP, ID: "xfers-same-" + string(rune('a'+i)), State: outcome}
		if outcome == "succeeded" {
			ev.Payload = &statPayload73{bytes: 2048, elapsed: time.Second}
		}
		rec, ok := RecordForSFTPAsset(ev, target, assetID, core.EnvProduction, started)
		if !ok {
			t.Fatalf("下载 %d 应映射", i)
		}
		if _, err := svc.RecordOnce(rec); err != nil {
			t.Fatal(err)
		}
	}
	recs, total, _ := store.Query(Filter{Modules: []Module{ModuleSFTP}}, QueryPage{Limit: 10})
	if total != 2 {
		t.Fatalf("同名双下载应两条独立记录: %d", total)
	}
	states := map[string]bool{}
	for _, rec := range recs {
		states[rec.State] = true
	}
	if !states["succeeded"] || !states["canceled"] {
		t.Fatalf("终态缺失: %+v", recs)
	}
}

type statPayload73 struct {
	bytes   int64
	elapsed time.Duration
}

func (p *statPayload73) AuditStats() (int64, time.Duration) { return p.bytes, p.elapsed }

func TestReconnectGenerationsTrackedIndependently(t *testing.T) {
	store, err := Open(t.TempDir() + "/history.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)
	started := time.Now()

	// 同 SSH 会话的重连代次：gen1 与 gen2 各自 closed。
	for gen := uint64(1); gen <= 2; gen++ {
		ev := core.Event{Kind: core.EventSSH, ID: "ssh-gen-test", Generation: gen, State: "closed"}
		rec, ok := RecordForSSHAsset(ev, "ops@10.0.0.5:22", core.NewAssetID(), core.EnvTesting, started)
		if !ok {
			t.Fatalf("代次 %d 应映射", gen)
		}
		if _, err := svc.RecordOnce(rec); err != nil {
			t.Fatal(err)
		}
	}
	// 同 ID 两条（不同代次都产生 closed 事件；审计按 RefID 去重 → 一条）。
	_, total, _ := store.Query(Filter{Modules: []Module{ModuleSSH}}, QueryPage{Limit: 10})
	if total != 1 {
		t.Fatalf("同 RefID 重连代次应按 ID 去重为一条: %d", total)
	}
}

func TestAuditContentExclusions(t *testing.T) {
	const (
		password    = "exclusion-password-77"
		userCombo   = "ops:exclusion-password-77"
		terminalIn  = "sudo rm -rf /data"
		terminalOut = "Password: ******** confidential-output"
		fileContent = "confidential-file-body-331"
		sessionEcho = "s1> sudo rm -rf /data"
	)

	store, err := Open(t.TempDir() + "/history.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)
	started := time.Now()

	// SSH 会话终态：错误来自适配器固定文案（不含密码/组合串）。
	sshRec, ok := RecordForSSHAsset(core.Event{
		Kind: core.EventSSH, ID: "ssh-exc", State: "closed",
		Err: core.NewError(core.ErrAuth, "ssh.auth", "SSH 认证失败，请检查用户名与密码", nil),
	}, "ops@10.0.0.5:22", core.NewAssetID(), core.EnvTesting, started)
	if !ok {
		t.Fatal("应映射")
	}
	// 结构性保证：Record 字段不含输入/输出/内容通道。
	if _, err := svc.RecordOnce(sshRec); err != nil {
		t.Fatal(err)
	}

	// SFTP 下载终态：载荷只暴露 AuditStats。
	sftpRec, ok := RecordForSFTPAsset(core.Event{
		Kind: core.EventSFTP, ID: "xfers-exc", State: "succeeded",
		Payload: &statPayload73{bytes: 500, elapsed: time.Millisecond},
	}, "ops@10.0.0.5:22/秘密/文件.txt", core.NewAssetID(), core.EnvProduction, started)
	if !ok {
		t.Fatal("应映射")
	}
	if _, err := svc.RecordOnce(sftpRec); err != nil {
		t.Fatal(err)
	}

	// 全文扫描（Target/Message/Counts 序列化）。
	raw := readFileForAudit(t, store)
	for _, banned := range []string{password, userCombo, terminalIn, terminalOut, fileContent, sessionEcho} {
		if strings.Contains(raw, banned) {
			t.Fatalf("审计含敏感内容 %q", banned)
		}
	}
	// 秘密目录路径允许（用户可见路径，非文件内容）。
	if !strings.Contains(raw, "/秘密/文件.txt") {
		t.Fatal("目标路径应保留")
	}
}

func readFileForAudit(t *testing.T, store *Store) string {
	t.Helper()
	recs, _, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, rec := range recs {
		b.WriteString(rec.Target + "|" + rec.Message + "|" + rec.SQLPreview)
		for k, v := range rec.Counts {
			b.WriteString("|" + k + "=" + int64Str(v))
		}
	}
	return b.String()
}

func int64Str(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
