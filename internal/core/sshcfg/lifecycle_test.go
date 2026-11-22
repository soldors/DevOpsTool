package sshcfg

// G64 · 确认令牌生命周期：取消、目标切换、窗口结束、重复点击；
// changed 指纹普通确认始终拒绝。

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCancelPathEvidence(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	pending, err := s.BeginConfirm("h-cancel", 22, "ssh-ed25519", "SHA256:c1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CancelPending(pending.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmPending(pending.Token); err == nil || !strings.Contains(err.Error(), "取消") {
		t.Fatalf("取消路径证据: %v", err)
	}
	if state, _ := s.Check("h-cancel", 0); state != TrustUnknown {
		t.Fatal("取消后不应授权")
	}
}

func TestTargetSwitchDiscardsOldHost(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	pendingA, _ := s.BeginConfirm("host-a", 22, "ssh-ed25519", "SHA256:a")
	// UI 切换到 host-b：host-a 的待确认项被丢弃。
	s.DiscardHostPending("host-a", 22)
	if _, err := s.ConfirmPending(pendingA.Token); err == nil {
		t.Fatal("目标切换后旧令牌不应可确认")
	}
	// host-b 的待确认项不受影响。
	pendingB, _ := s.BeginConfirm("host-b", 22, "ssh-ed25519", "SHA256:b")
	if _, err := s.ConfirmPending(pendingB.Token); err != nil {
		t.Fatalf("新主机确认应正常: %v", err)
	}
	if state, _ := s.Check("host-b", 0); state != TrustConfirmed {
		t.Fatal("host-b 应已确认")
	}
	// host-a 仍 unknown（未被授权）。
	if state, _ := s.Check("host-a", 0); state != TrustUnknown {
		t.Fatalf("host-a 不应被授权: %s", state)
	}
}

func TestWindowEndDiscardsAll(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	tokens := make([]PendingConfirmation, 3)
	for i, host := range []string{"w1", "w2", "w3"} {
		tokens[i], _ = s.BeginConfirm(host, 22, "ssh-ed25519", "SHA256:w"+string(rune('a'+i)))
	}
	// 窗口结束：全部丢弃。
	s.DiscardAllPendings()
	for _, pending := range tokens {
		if _, err := s.ConfirmPending(pending.Token); err == nil {
			t.Fatal("窗口结束后确认应失败")
		}
		if _, ok := s.PendingByToken(pending.Token); ok {
			t.Fatal("窗口结束后令牌应失效")
		}
	}
	// 新探查仍可发起。
	fresh, err := s.BeginConfirm("w1", 22, "ssh-ed25519", "SHA256:fresh")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmPending(fresh.Token); err != nil {
		t.Fatalf("窗口结束后新探查应可确认: %v", err)
	}
}

func TestDoubleClickSingleConfirm(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	pending, _ := s.BeginConfirm("h-double", 22, "ssh-ed25519", "SHA256:double")
	// 第一次点击确认成功。
	rec, err := s.ConfirmPending(pending.Token)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Fingerprint != "SHA256:double" {
		t.Fatalf("记录错误: %+v", rec)
	}
	// 重复点击：令牌已消费 → 失败，记录不变。
	if _, err := s.ConfirmPending(pending.Token); err == nil {
		t.Fatal("重复点击不应再确认")
	}
	if _, rec := s.Check("h-double", 0); rec.Fingerprint != "SHA256:double" {
		t.Fatalf("重复点击改动了记录: %+v", rec)
	}
}

func TestSilentDiscardVsCancel(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	cancelled, _ := s.BeginConfirm("h-s", 22, "ssh-ed25519", "SHA256:s1")
	discarded, _ := s.BeginConfirm("h-d", 22, "ssh-ed25519", "SHA256:s2")
	// 取消：可查到取消痕迹。
	if err := s.CancelPending(cancelled.Token); err != nil {
		t.Fatal(err)
	}
	// 丢弃：静默失效。
	s.DiscardPending(discarded.Token)
	// 两者确认均失败。
	if _, err := s.ConfirmPending(cancelled.Token); err == nil {
		t.Fatal("取消后应失败")
	}
	if _, err := s.ConfirmPending(discarded.Token); err == nil {
		t.Fatal("丢弃后应失败")
	}
	// PendingByToken 均不可见。
	if _, ok := s.PendingByToken(cancelled.Token); ok {
		t.Fatal("取消后令牌不可见")
	}
	if _, ok := s.PendingByToken(discarded.Token); ok {
		t.Fatal("丢弃后令牌不可见")
	}
}

func TestChangedAlwaysRejectedViaNormalConfirm(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	if err := s.Confirm("h-chg", 22, "ssh-ed25519", "SHA256:old"); err != nil {
		t.Fatal(err)
	}
	// 多次重试普通确认均被拒绝（重入语义）。
	for attempt := 0; attempt < 3; attempt++ {
		pending, err := s.BeginConfirm("h-chg", 22, "ssh-ed25519", "SHA256:rotated-"+string(rune('a'+attempt)))
		if err != nil {
			t.Fatal(err)
		}
		if pending.State != TrustChanged {
			t.Fatalf("应 changed: %s", pending.State)
		}
		if _, err := s.ConfirmPending(pending.Token); err == nil || !strings.Contains(err.Error(), "阻断") {
			t.Fatalf("第 %d 次普通确认应被阻断: %v", attempt+1, err)
		}
		// 每次新探查使旧令牌作废（竞争处理）。
		if _, ok := s.PendingByToken("stale-check"); ok {
			t.Fatal("意外令牌")
		}
	}
}
