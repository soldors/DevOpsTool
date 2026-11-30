package audit

// G95 · 多代归档、保留清理与中断恢复的回归。
//
// 覆盖：多代轮转与保留清理、轮转移位失败（含归档被锁的等效注入）、
// 短写、损坏/半行/未知版本行、真实子进程在轮转移位中中断、写者锁
// 拒绝与接管。全部使用隔离目录并核对文件与记录数量。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

func fileSHA256Audit(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func recordLine(n int) Record {
	return Record{Module: ModuleSQL, Action: "run-query",
		RefID: fmt.Sprintf("run-%03d", n), State: "succeeded", Target: "t"}
}

// TestMultiGenerationRotationAndRetention：小阈值 + 两代保留 → 轮转
// 产生 .1/.2；超限最老代被覆盖；ReadAll 按历史顺序返回全部记录。
func TestMultiGenerationRotationAndRetention(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"), Options{MaxBytes: 64, MaxArchives: 2})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		if err := store.Append(recordLine(i)); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	store.Close()

	// 保留上限：最多 current + .1 + .2，不存在 .3。
	for _, name := range []string{"history.jsonl", "history.jsonl.1", "history.jsonl.2"} {
		if _, statErr := os.Stat(filepath.Join(dir, name)); statErr != nil {
			t.Fatalf("保留范围内文件缺失: %s %v", name, statErr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dir, "history.jsonl.3")); !os.IsNotExist(statErr) {
		t.Fatal("超出保留上限的代不应存在")
	}
	reopened, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"), Options{MaxBytes: 64, MaxArchives: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recs, damaged, err := reopened.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// 保留语义（明确列出）：每代恰好 1 条记录，3 个文件 = 保留范围内
	// 3 条（最老代在前）；超出保留代数的 r0–r2 已被轮转覆盖删除。
	if len(recs) != 3 || damaged != 0 {
		t.Fatalf("保留范围内记录数: %d/%d", len(recs), damaged)
	}
	for i, rec := range recs {
		if rec.RefID != fmt.Sprintf("run-%03d", i+3) {
			t.Fatalf("历史顺序不符: [%d]=%s", i, rec.RefID)
		}
	}
	// 跨代幂等去重：保留范围内重放旧 RefID 不再写入。
	svc := NewService(reopened)
	inserted, err := svc.RecordOnce(recordLine(3))
	if err != nil || inserted {
		t.Fatalf("跨代去重失败: inserted=%v err=%v", inserted, err)
	}
	// 保留范围外语义：r0 已被删除，重放会作为新记录写入（明确列出）。
	inserted, err = svc.RecordOnce(recordLine(0))
	if err != nil || !inserted {
		t.Fatalf("保留范围外记录应作为新记录写入: %v", err)
	}
	// 新 RefID 仍可写入。
	inserted, err = svc.RecordOnce(recordLine(99))
	if err != nil || !inserted {
		t.Fatalf("新记录应写入: %v", err)
	}
}

// TestRotationShiftFailureKeepsCurrentIntact：移位失败（模拟归档被锁）
// → Append 报错、当前文件 SHA256 不变、记录零丢失；解除后重试成功。
func TestRotationShiftFailureKeepsCurrentIntact(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	store, err := OpenWithOptions(path, Options{MaxBytes: 64, MaxArchives: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Append(recordLine(0)); err != nil {
		t.Fatal(err)
	}
	// 先产生 .1（首个轮转无移位；第二个记录触发后才有移位可言）。
	if err := store.Append(recordLine(1)); err != nil {
		t.Fatal(err)
	}
	before := fileSHA256Audit(path)
	// 注入：.1 → .2 的移位失败（等效于归档被外部锁占用）。
	var shiftCalls int
	store.SetReplaceFileForTest(func(from, to string) error {
		if strings.HasSuffix(to, ".2") {
			shiftCalls++
			return fmt.Errorf("inject: archive locked")
		}
		return os.Rename(from, to)
	})
	err = store.Append(recordLine(1))
	if err == nil || !strings.Contains(err.Error(), "移位失败") {
		t.Fatalf("移位失败应中止轮转: %v", err)
	}
	if shiftCalls != 1 {
		t.Fatalf("移位调用次数不符: %d", shiftCalls)
	}
	if fileSHA256Audit(path) != before {
		t.Fatal("轮转失败后当前文件被改动")
	}
	// 记录零丢失：注入解除后重试，全部记录按历史顺序可读
	// （.2=r0，.1=r1，current=r2）。
	store.SetReplaceFileForTest(nil)
	if err := store.Append(recordLine(2)); err != nil {
		t.Fatalf("解除注入后重试应成功: %v", err)
	}
	recs, damaged, err := store.ReadAll()
	if err != nil || damaged != 0 || len(recs) != 3 {
		t.Fatalf("记录零丢失: %d/%d %v", len(recs), damaged, err)
	}
	for i, rec := range recs {
		if rec.RefID != fmt.Sprintf("run-%03d", i) {
			t.Fatalf("历史顺序不符: [%d]=%s", i, rec.RefID)
		}
	}
	store.Close()
}

// TestShortWriteKeepsPriorRecords：短写 → Append 报错；重开后此前记录
// 完整，半行被尾行修复机制隔离（计入损坏行）。
func TestShortWriteKeepsPriorRecords(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Append(recordLine(0)); err != nil {
		t.Fatal(err)
	}
	store.SetWriteFnForTest(func(data []byte) (int, error) {
		// 模拟真实短写：把前半字节写入文件后返回短写计数。
		f, werr := os.OpenFile(filepath.Join(dir, "history.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
		if werr != nil {
			return 0, werr
		}
		half := len(data) / 2
		n, _ := f.Write(data[:half])
		f.Close()
		return n, nil // n < len(data) → ErrShortWrite
	})
	err = store.Append(recordLine(1))
	if err == nil {
		t.Fatal("短写应报错")
	}
	store.Close()

	reopened, err := Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recs, damaged, err := reopened.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) < 1 || recs[0].RefID != "run-000" {
		t.Fatalf("此前记录必须完整保留: %+v", recs)
	}
	if damaged != 1 {
		t.Fatalf("半行应计为损坏行: %d", damaged)
	}
}

// TestDamagedAndUnknownVersionLinesSkipped：损坏行/半行/未知版本行逐
// 代跳过，其他记录不丢失。
func TestDamagedAndUnknownVersionLinesSkipped(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	good := Record{Module: ModuleSQL, Action: "run-query", RefID: "run-good", State: "succeeded", Target: "t"}
	gb, _ := json.Marshal(good)
	content := strings.Join([]string{
		string(gb),
		"{broken json",
		`{"v":99,"id":"future","module":"sql","refId":"future"}`,
		string(gb)[:10], // 半行（无换行结尾时补 \n 后成为损坏行）
		"",
		string(gb),
	}, "\n")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	recs, damaged, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || damaged != 3 {
		t.Fatalf("损坏/未知版本行应跳过: records=%d damaged=%d", len(recs), damaged)
	}
	if recs[0].RefID != "run-good" || recs[1].RefID != "run-good" {
		t.Fatalf("有效记录不符: %+v", recs)
	}
}

// TestWriterLockRefusalAndTakeover：活跃写者存在时第二个 Open 拒绝；
// 持有者关闭后可重新获取。
func TestWriterLockRefusalAndTakeover(t *testing.T) {
	dir := t.TempDir()
	first, err := Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := Open(filepath.Join(dir, "history.jsonl"))
	if err == nil {
		second.Close()
		first.Close()
		t.Fatal("活跃写者存在时第二个 Open 应拒绝")
	}
	if !core.IsKind(err, core.ErrState) {
		t.Fatalf("拒绝错误分类不符: %v", err)
	}
	first.Close()
	third, err := Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatalf("持有者关闭后应可重新获取: %v", err)
	}
	third.Close()
}

// TestRotateInterruptionSubprocess：真实子进程在轮转移位中退出——
// 中断前记录全部可读、去重保持、追加可继续。
func TestRotateInterruptionSubprocess(t *testing.T) {
	if dir := os.Getenv("OPSTOOL_AUDIT_CRASH_DIR"); dir != "" {
		// 子进程：第 .1 → .2 移位时真实退出（70）。
		store, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"), Options{MaxBytes: 64, MaxArchives: 2})
		if err != nil {
			fmt.Fprintln(os.Stderr, "helper open:", err)
			os.Exit(3)
		}
		store.SetReplaceFileForTest(func(from, to string) error {
			fmt.Fprintln(os.Stderr, "shift:", from, "->", to)
			if strings.HasSuffix(to, ".2") {
				fmt.Fprintln(os.Stderr, "crash at .2 shift")
				os.Exit(70)
			}
			return os.Rename(from, to)
		})
		for i := 0; ; i++ {
			if err := store.Append(recordLine(i)); err != nil {
				fmt.Fprintln(os.Stderr, "helper append:", err)
				os.Exit(4)
			}
		}
	}
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(exe, "-test.run", "^TestRotateInterruptionSubprocess$", "-test.v")
	child.Env = append(os.Environ(), "OPSTOOL_AUDIT_CRASH_DIR="+dir)
	out, runErr := child.CombinedOutput()
	var code int
	if ee, ok := runErr.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if runErr != nil {
		t.Fatalf("helper 启动失败: %v", runErr)
	}
	if code != 70 {
		t.Fatalf("helper 应以 70 退出，实际 %d：%s", code, out)
	}
	t.Logf("helper 移位日志: %s", strings.ReplaceAll(string(out), "\n", " | "))

	// 中断位置：子进程在 .1→.2 移位的 rename 之前真实退出（os.Exit），
	// 因此 .2 尚不存在；.1=[r0] 与 current=[r1] 各自完整。
	if _, statErr := os.Stat(filepath.Join(dir, "history.jsonl.2")); !os.IsNotExist(statErr) {
		t.Fatal("移位前中断时 .2 不应存在")
	}

	// 冷启动核对（与中断前相同的保留策略）：中断前的记录全部可读。
	reopened, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"), Options{MaxBytes: 64, MaxArchives: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recs, damaged, err := reopened.ReadAll()
	if err != nil || damaged != 0 {
		t.Fatalf("中断后读取失败: %d %v", damaged, err)
	}
	if len(recs) != 2 || recs[0].RefID != "run-000" || recs[1].RefID != "run-001" {
		t.Fatalf("中断前记录应完整且有序: %+v", recs)
	}
	// 幂等去重：重放中断前 RefID 不再写入。
	svc := NewService(reopened)
	inserted, err := svc.RecordOnce(recs[0])
	if err != nil || inserted {
		t.Fatalf("中断后去重失效: inserted=%v err=%v", inserted, err)
	}
	// 新 RefID 写入触发轮转：完成上次未竟的 .1→.2 移位，.2=[r0]。
	inserted, err = svc.RecordOnce(recordLine(999))
	if err != nil || !inserted {
		t.Fatalf("中断后新记录应写入: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "history.jsonl.2")); statErr != nil {
		t.Fatalf("追加后轮转应完成移位产生 .2: %v", statErr)
	}
	recs, damaged, err = reopened.ReadAll()
	if err != nil || damaged != 0 || len(recs) != 3 ||
		recs[0].RefID != "run-000" || recs[1].RefID != "run-001" || recs[2].RefID != "run-999" {
		t.Fatalf("续写后历史顺序不符: %+v / %d", recs, damaged)
	}
}
