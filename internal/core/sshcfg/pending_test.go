package sshcfg

// G34 · 待确认指纹绑定：老确认/取消后确认/主机切换/竞争确认均无法授权；
// 变更指纹显式阻断并走独立人工核验路径。

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"opstool/internal/core"
)

func TestPendingConfirmFlow(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	pending, err := s.BeginConfirm("10.0.0.9", 22, "ssh-ed25519", "SHA256:new-host")
	if err != nil {
		t.Fatal(err)
	}
	if pending.State != TrustUnknown {
		t.Fatalf("首次探查应 unknown: %s", pending.State)
	}
	if _, ok := s.PendingByToken(pending.Token); !ok {
		t.Fatal("令牌应可查询")
	}
	rec, err := s.ConfirmPending(pending.Token)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Host != "10.0.0.9:22" || rec.Fingerprint != "SHA256:new-host" || rec.ReConfirmed {
		t.Fatalf("记录错误: %+v", rec)
	}
	// 令牌一次性：再次确认失败。
	if _, err := s.ConfirmPending(pending.Token); !isStateErr(err) {
		t.Fatalf("令牌应失效: %v", err)
	}
	if _, ok := s.PendingByToken(pending.Token); ok {
		t.Fatal("确认后令牌应删除")
	}
}

func TestCancelThenConfirmRejected(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	pending, _ := s.BeginConfirm("10.0.0.10", 22, "ssh-ed25519", "SHA256:fp")
	if err := s.CancelPending(pending.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmPending(pending.Token); !isStateErr(err) {
		t.Fatalf("取消后确认应拒绝: %v", err)
	}
	// 主机仍为 unknown（未被授权）。
	if state, _ := s.Check("10.0.0.10", 0); state != TrustUnknown {
		t.Fatalf("取消后不应写入信任: %s", state)
	}
}

func TestStaleConfirmationCannotAuthorize(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	first, _ := s.BeginConfirm("10.0.0.11", 22, "ssh-ed25519", "SHA256:v1")
	// 同主机再次探查：旧令牌作废。
	second, _ := s.BeginConfirm("10.0.0.11", 22, "ssh-ed25519", "SHA256:v2")
	if _, ok := s.PendingByToken(first.Token); ok {
		t.Fatal("旧令牌应被新探查作废")
	}
	if _, err := s.ConfirmPending(first.Token); !isStateErr(err) {
		t.Fatalf("老确认无法授权: %v", err)
	}
	// 最新令牌可确认，落盘的是最新指纹。
	rec, err := s.ConfirmPending(second.Token)
	if err != nil || rec.Fingerprint != "SHA256:v2" {
		t.Fatalf("最新确认失败: %+v %v", rec, err)
	}
}

func TestHostSwitchCannotAuthorizeOtherHost(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	// host-a 与 host-b 各自的探查令牌互相独立。
	tokenA, _ := s.BeginConfirm("host-a", 22, "ssh-ed25519", "SHA256:a")
	tokenB, _ := s.BeginConfirm("host-b", 22, "ssh-ed25519", "SHA256:b")
	// host-a 的令牌只能确认 host-a（确认操作不接受主机参数 —— 结构性防护）。
	rec, err := s.ConfirmPending(tokenA.Token)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Host != "host-a:22" {
		t.Fatalf("令牌应绑定其探查主机: %+v", rec)
	}
	// host-b 的令牌独立有效，确认后也只影响 host-b。
	recB, err := s.ConfirmPending(tokenB.Token)
	if err != nil {
		t.Fatal(err)
	}
	if recB.Host != "host-b:22" {
		t.Fatalf("host-b 记录错误: %+v", recB)
	}
	if state, recA := s.Check("host-a", 0); state != TrustConfirmed || recA.Fingerprint != "SHA256:a" {
		t.Fatalf("host-a 状态错误: %s %+v", state, recA)
	}
	if state, recB2 := s.Check("host-b", 0); state != TrustConfirmed || recB2.Fingerprint != "SHA256:b" {
		t.Fatalf("host-b 状态错误: %s %+v", state, recB2)
	}
}
func TestRacingConfirmationSingleWinner(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	p1, _ := s.BeginConfirm("h", 22, "ssh-ed25519", "SHA256:r1")
	p2, _ := s.BeginConfirm("h", 22, "ssh-ed25519", "SHA256:r2")

	var mu sync.Mutex
	winners := 0
	var wg sync.WaitGroup
	for _, token := range []string{p1.Token, p2.Token} {
		wg.Add(1)
		go func(tok string) {
			defer wg.Done()
			if _, err := s.ConfirmPending(tok); err == nil {
				mu.Lock()
				winners++
				mu.Unlock()
			}
		}(token)
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("竞争确认应恰一个成功: %d", winners)
	}
	// 落盘指纹属于获胜令牌之一。
	_, rec := s.Check("h", 0)
	if rec.Fingerprint != "SHA256:r1" && rec.Fingerprint != "SHA256:r2" {
		t.Fatalf("落盘指纹异常: %+v", rec)
	}
}

func TestChangedFingerprintExplicitlyBlocked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trust.json")
	s := mustOpen(t, path)
	if err := s.Confirm("10.0.0.20", 22, "ssh-ed25519", "SHA256:original"); err != nil {
		t.Fatal(err)
	}
	// 服务器密钥变化后的探查：State=changed。
	pending, err := s.BeginConfirm("10.0.0.20", 22, "ssh-ed25519", "SHA256:rotated")
	if err != nil {
		t.Fatal(err)
	}
	if pending.State != TrustChanged {
		t.Fatalf("应标记 changed: %s", pending.State)
	}
	// 普通确认显式阻断。
	if _, err := s.ConfirmPending(pending.Token); !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("变更指纹应阻断: %v", err)
	}
	// 原记录未被改动。
	if _, rec := s.Check("10.0.0.20", 0); rec.Fingerprint != "SHA256:original" {
		t.Fatalf("原记录被改动: %+v", rec)
	}
	// 独立人工核验路径：确认新指纹，ReConfirmed 标记。
	rec, err := s.ConfirmPendingAfterReview(pending.Token)
	if err != nil {
		t.Fatalf("人工核验确认失败: %v", err)
	}
	if rec.Fingerprint != "SHA256:rotated" || !rec.ReConfirmed {
		t.Fatalf("核验记录错误: %+v", rec)
	}
	reopened := mustOpen(t, path)
	_, rec2 := reopened.Check("10.0.0.20", 0)
	if rec2.Fingerprint != "SHA256:rotated" || !rec2.ReConfirmed {
		t.Fatalf("核验结果未持久化: %+v", rec2)
	}
}

func TestLegacyFileWithPending(t *testing.T) {
	// 旧信任文件 + 新确认流程共存。
	path := filepath.Join(t.TempDir(), "trust.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"records":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := mustOpen(t, path)
	pending, err := s.BeginConfirm("10.0.0.30", 22, "ssh-ed25519", "SHA256:mixed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmPending(pending.Token); err != nil {
		t.Fatal(err)
	}
	if state, _ := s.Check("10.0.0.30", 0); state != TrustConfirmed {
		t.Fatal("旧文件上确认应生效")
	}
}

func isStateErr(err error) bool {
	return core.IsKind(err, core.ErrState) || core.IsKind(err, core.ErrNotFound)
}
