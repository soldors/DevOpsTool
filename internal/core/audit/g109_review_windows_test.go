//go:build windows

package audit

// G109 · 悬空恢复条目（.pending/.retiring 上的悬空联接/符号链接）不能
// 漏判为"已还原"的常规套件回归（与 review-dd33f5b8 overlay 等价）。

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

// TestAuditG109AbortedPreservesDanglingRecoveryEntry：aborted WAL 清理
// 前按条目本身核验 .pending/.retiring——悬空联接条目（链接目标已删）
// 是残留恢复材料 → Open 返回 ErrStorage、WAL 字节不变、联接条目原样。
func TestAuditG109AbortedPreservesDanglingRecoveryEntry(t *testing.T) {
	for _, suffix := range []string{".pending", ".retiring"} {
		t.Run(suffix, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "history.jsonl")
			opts := Options{MaxBytes: 1, MaxArchives: 2}
			s, err := OpenWithOptions(path, opts)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 3; i++ {
				if err := s.Append(recordLine(i)); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			steps, err := s.rotatePlanLocked()
			if err != nil {
				t.Fatal(err)
			}
			if err := s.writeRotateJournal(&rotateJournal{
				Version: rotateJournalVersion, Phase: rotatePhaseAborted,
				Steps: steps, Done: 3, RollbackDone: 4,
			}); err != nil {
				t.Fatal(err)
			}
			wal := s.rotateJournalPath()
			before, err := os.ReadFile(wal)
			if err != nil {
				t.Fatal(err)
			}
			link := path + suffix
			target := filepath.Join(dir, "missing-target")
			if err := os.Mkdir(target, 0o700); err != nil {
				t.Fatal(err)
			}
			g107Junction(t, link, target)
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			// 夹具自检：条目在（Lstat）、目标缺失（Stat 跟随链接）。
			if _, err := os.Lstat(link); err != nil {
				t.Fatalf("junction entry absent: %v", err)
			}
			if _, err := os.Stat(link); !os.IsNotExist(err) {
				t.Fatalf("junction target should be missing: %v", err)
			}
			reopened, openErr := OpenWithOptions(path, opts)
			if reopened != nil {
				reopened.Close()
			}
			after, readErr := os.ReadFile(wal)
			if !core.IsKind(openErr, core.ErrStorage) || readErr != nil || !bytes.Equal(before, after) {
				t.Fatalf("dangling recovery entry must preserve WAL: openErr=%v walReadErr=%v walUnchanged=%v",
					openErr, readErr, bytes.Equal(before, after))
			}
			// 联接条目原样保留（未被清理或改动）。
			if _, err := os.Lstat(link); err != nil {
				t.Fatalf("junction entry was changed: %v", err)
			}
		})
	}
}

// TestAuditG109RecoveryPendingSeesDanglingEntry：悬空的恢复条目对
// recoveryPendingLocked / guardRecoveryMaterials 同样可见——恢复未完成
// 状态对读接口可见、新轮转被拒绝。
func TestAuditG109RecoveryPendingSeesDanglingEntry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	opts := Options{MaxBytes: 1, MaxArchives: 2}
	s, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := s.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	steps, err := s.rotatePlanLocked()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseActive,
		Steps: steps, Done: 2, RollbackDone: 1,
	}); err != nil {
		t.Fatal(err)
	}
	link := path + ".retiring"
	target := filepath.Join(dir, "gone")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	g107Junction(t, link, target)
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	pending := s.recoveryPendingLocked()
	s.mu.Unlock()
	if !pending {
		t.Fatal("悬空恢复条目应使恢复状态保持未完成")
	}
	if err := s.guardRecoveryMaterials(); err == nil {
		t.Fatal("悬空恢复条目应阻止新轮转")
	}
	// 读接口（ReadAll 走同一口径）应返回状态错误而非部分结果。
	if _, _, err := s.ReadAll(); !core.IsKind(err, core.ErrState) {
		t.Fatalf("悬空恢复条目下 ReadAll 应返回状态错误: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
