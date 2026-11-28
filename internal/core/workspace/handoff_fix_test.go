package workspace

// G88 · 三项联审修复的入库回归：
//  1. 备份失败/替换失败均保持配置一致（SHA256 对照）+ 回滚失败保留材料；
//  2. RecoverPending 与 Apply 共用排他锁（忙/双 Apply 单提交/接管恢复）；
//  3. 冻结拒绝引用待补变量（零出站），未引用不阻塞，受保护解析兼容。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core/apicfg"
)

func sha256File(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// TestApplyBackupFailurePreservesAllFiles：第二份备份失败时，全部目标
// 文件 SHA256 与导入前一致，且正常重试成功。
func TestApplyBackupFailurePreservesAllFiles(t *testing.T) {
	pkg, _ := makePackage(t)
	target := sampleSource(t)
	digestsBefore := map[string]string{}
	for _, name := range planTargetFiles {
		p := filepath.Join(target, name)
		if _, err := os.Stat(p); err == nil {
			digestsBefore[name] = sha256File(t, p)
		}
	}
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Apply(pkg, plan, target, ApplyOptions{
		Rule: ConflictReplace,
		FaultInject: func(stage ApplyStage) error {
			if stage == StageStaged {
				// 让第二份备份必然失败：备份路径被目录占据。
				return os.Mkdir(filepath.Join(target, APIFile+backupSuffix), 0o700)
			}
			return nil
		},
	})
	if err == nil {
		t.Fatal("备份失败应报错")
	}
	for name, want := range digestsBefore {
		if got := sha256File(t, filepath.Join(target, name)); got != want {
			t.Fatalf("备份失败后 %s 内容被改动", name)
		}
	}
	// 清除目录障碍后正常重试成功。
	if err := os.RemoveAll(filepath.Join(target, APIFile+backupSuffix)); err != nil {
		t.Fatal(err)
	}
	plan2, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(pkg, plan2, target, ApplyOptions{Rule: ConflictReplace}); err != nil {
		t.Fatalf("重试应成功: %v", err)
	}
}

// TestApplyRenameFailureRollsBackAll：替换中途失败（第二份暂存缺失）
// → 完整回滚，全部文件与导入前一致。
func TestApplyRenameFailureRollsBackAll(t *testing.T) {
	pkg, _ := makePackage(t)
	target := sampleSource(t)
	digestsBefore := map[string]string{}
	for _, name := range planTargetFiles {
		digestsBefore[name] = sha256File(t, filepath.Join(target, name))
	}
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Apply(pkg, plan, target, ApplyOptions{
		Rule: ConflictReplace,
		FaultInject: func(stage ApplyStage) error {
			if stage == StageStaged {
				// 删除第二个暂存文件 → 替换阶段中途失败。
				return os.Remove(filepath.Join(target, stagePrefix+"x", APIFile))
			}
			return nil
		},
	})
	if err == nil {
		t.Fatal("替换失败应报错")
	}
	for name, want := range digestsBefore {
		if got := sha256File(t, filepath.Join(target, name)); got != want {
			t.Fatalf("回滚后 %s 未恢复导入前内容", name)
		}
	}
}

// TestRecoverBusyDuringApply：活跃导入期间恢复必须"工作区忙"且零副作用。
func TestRecoverBusyDuringApply(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop")
	_, err = Apply(pkg, plan, target, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		if stage != StageStaged {
			return nil
		}
		report, recoverErr := RecoverPending(target)
		if recoverErr == nil || !strings.Contains(recoverErr.Error(), "工作区忙") {
			t.Errorf("活跃导入期间恢复应返回工作区忙: report=%+v err=%v", report, recoverErr)
		}
		if _, statErr := os.Stat(filepath.Join(target, journalName)); statErr != nil {
			t.Error("导入日志不得被删除")
		}
		if _, statErr := os.Stat(filepath.Join(target, lockName)); statErr != nil {
			t.Error("活跃锁不得被删除")
		}
		entries, _ := os.ReadDir(target)
		stageFound := false
		for _, e := range entries {
			if len(e.Name()) > len(stagePrefix) && e.Name()[:len(stagePrefix)] == stagePrefix {
				stageFound = true
			}
		}
		if !stageFound {
			t.Error("暂存目录不得被删除")
		}
		if _, err := os.Stat(filepath.Join(target, AssetsFile)); !os.IsNotExist(err) {
			t.Error("空目标不得出现半成品文件")
		}
		return stop
	}})
	if !errors.Is(err, stop) {
		t.Fatalf("应到达注入点: %v", err)
	}
	// 活跃导入正常继续提交（锁未被破坏）。
	report, err := Apply(pkg, plan, target, ApplyOptions{})
	if err != nil {
		t.Fatalf("活跃导入应继续完成: %v", err)
	}
	if report.Added == 0 {
		t.Fatalf("导入应成功: %+v", report)
	}
}

// TestApplyConcurrentOnlyOneCommits：两个 Apply 并发只允许一个进入提交。
func TestApplyConcurrentOnlyOneCommits(t *testing.T) {
	pkg, _ := makePackage(t)
	target := t.TempDir()
	plan, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var secondErr error
	_, err = Apply(pkg, plan, target, ApplyOptions{FaultInject: func(stage ApplyStage) error {
		if stage != StageStaged {
			return nil
		}
		_, secondErr = Apply(pkg, plan, target, ApplyOptions{})
		return errors.New("停止第一个导入以便断言")
	}})
	if err == nil {
		t.Fatal("第一个导入应被注入停止")
	}
	if secondErr == nil || !strings.Contains(secondErr.Error(), "单写者") {
		t.Fatalf("第二个 Apply 应被单写者锁拒绝: %v", secondErr)
	}
}

// TestRecoverTakeoverAfterProcessExit：进程持锁中断退出后，冷启动接管
// 恢复，回滚到完整旧配置，且可安全重试（真实子进程场景）。
func TestRecoverTakeoverAfterProcessExit(t *testing.T) {
	if dir := os.Getenv("OPSTOOL_WS_HELPER_DIR"); dir != "" {
		// 子进程：Apply 完成全部替换后（StageRenamed）直接退出——
		// 持锁死亡、日志 staged、备份在位。
		pkg, err := LoadPackage(os.Getenv("OPSTOOL_WS_HELPER_PKG"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "helper load:", err)
			os.Exit(3)
		}
		plan, err := BuildPlan(pkg, dir, nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "helper plan:", err)
			os.Exit(3)
		}
		_, _ = Apply(pkg, plan, dir, ApplyOptions{FaultInject: func(stage ApplyStage) error {
			if stage == StageRenamed {
				os.Exit(70)
			}
			return nil
		}})
		fmt.Fprintln(os.Stderr, "helper apply returned")
		os.Exit(4)
	}
	pkg, pkgPath := makePackage(t)
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, AssetsFile), []byte(`{"version":1,"assets":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildPlan(pkg, target, nil, nil); err != nil {
		t.Fatal(err)
	}
	// 子进程在持有锁的状态下中断退出。
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run", "^TestRecoverTakeoverAfterProcessExit$", "-test.v")
	cmd.Env = append(os.Environ(),
		"OPSTOOL_WS_HELPER_DIR="+target,
		"OPSTOOL_WS_HELPER_PKG="+pkgPath,
	)
	runErr := cmd.Run()
	var code int
	if ee, ok := runErr.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if runErr != nil {
		t.Fatalf("helper 启动失败: %v", runErr)
	}
	if code != 70 {
		t.Fatalf("helper 应以 70 退出，实际 %d", code)
	}
	// 冷启动：持有者进程已死亡（句柄由操作系统释放）→ 接管恢复
	// → 回滚到完整旧配置。
	rec, err := RecoverPending(target)
	if err != nil {
		t.Fatalf("冷启动恢复应接管: %v", err)
	}
	if !rec.RolledBack {
		t.Fatalf("应回滚未完成导入: %+v", rec)
	}
	raw, _ := os.ReadFile(filepath.Join(target, AssetsFile))
	if string(raw) != `{"version":1,"assets":[]}` {
		t.Fatalf("恢复后应为完整旧配置: %s", raw)
	}
	if _, err := os.Stat(filepath.Join(target, lockName)); !os.IsNotExist(err) {
		t.Fatal("恢复完成后锁应释放")
	}
	// 安全重试：恢复正常导入路径。
	plan2, err := BuildPlan(pkg, target, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(pkg, plan2, target, ApplyOptions{}); err != nil {
		t.Fatalf("恢复后重试应成功: %v", err)
	}
}

// TestFreezePendingReferenceStopsSendZeroOutbound：URL/头/正文引用待补
// 变量 → 冻结拒绝（只列待补名），发送零出站；补值后恢复；未引用不阻塞。
func TestFreezePendingReferenceStopsSendZeroOutbound(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer srv.Close()

	req := apicfg.Request{
		ID: "review", Method: apicfg.MethodPost, URL: srv.URL + "/{{missing-ok}}/x",
		Headers: []apicfg.Header{{Key: "X-Tag", Value: "{{pendingVar}}"}},
		Body:    `{"value":"{{pendingVar}}"}`,
	}
	env := &apicfg.Environment{ID: "review", Variables: []apicfg.Variable{
		{Key: "pendingVar", PendingValue: true},
		{Key: "missing-ok", Value: "v1"},
		{Key: "unreferenced", PendingValue: true}, // 待补但未被引用：不应阻塞
	}}
	_, err := apicfg.FreezeRequest(req, env)
	if err == nil || !strings.Contains(err.Error(), "待补") {
		t.Fatalf("引用待补变量应拒绝冻结: %v", err)
	}
	if strings.Contains(err.Error(), "unreferenced") || strings.Contains(err.Error(), "missing-ok") {
		t.Fatalf("错误只应指出被引用的待补变量: %v", err)
	}
	if hits != 0 {
		t.Fatalf("冻结拒绝后必须零出站: hits=%d", hits)
	}
	// 补值并清除待补状态 → 冻结成功。
	env.Variables[0].Value = "filled"
	env.Variables[0].PendingValue = false
	frozen, err := apicfg.FreezeRequest(req, env)
	if err != nil {
		t.Fatalf("补值后应恢复冻结: %v", err)
	}
	if frozen.Body != `{"value":"filled"}` || frozen.Headers[0].Value != "filled" {
		t.Fatalf("补值后替换应正常: %+v", frozen)
	}
	// 受保护变量解析与待补共存：受保护变量照常替换，未引用待补不阻塞。
	env2 := &apicfg.Environment{ID: "e2", Variables: []apicfg.Variable{
		{Key: "token", Secret: true, CredentialRef: "cred://x"},
		{Key: "plain", PendingValue: true},
	}}
	values := map[string]string{"token": "test-placeholder-secret"}
	frozen2, err := apicfg.FreezeRequestSecrets(apicfg.Request{
		ID: "r2", Method: apicfg.MethodGet, URL: srv.URL + "/{{token}}",
	}, env2, values)
	if err != nil {
		t.Fatalf("未引用待补变量不应阻塞受保护解析: %v", err)
	}
	if !strings.Contains(frozen2.URL, "test-placeholder-secret") {
		t.Fatalf("受保护变量应照常替换: %q", frozen2.URL)
	}
	// 引用待补变量时（与受保护变量同环境）仍拒绝。
	req3 := apicfg.Request{ID: "r3", Method: apicfg.MethodGet, URL: srv.URL + "/{{plain}}"}
	_, err = apicfg.FreezeRequestSecrets(req3, env2, values)
	if err == nil || !strings.Contains(err.Error(), "plain") {
		t.Fatalf("引用待补变量应拒绝: %v", err)
	}
}

// TestRecoverRejectsForeignPaths：日志含工作区外路径 → 不访问外部，
// 按本地备份回退。
func TestRecoverRejectsForeignPaths(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, AssetsFile), []byte(`{"version":1,"assets":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	foreign := filepath.Join(outside, "evil.json")
	if err := os.WriteFile(foreign, []byte("evil"), 0o600); err != nil {
		t.Fatal(err)
	}
	journal := importJournal{Version: 1, State: "staged", StageDir: outside,
		Files: []journalFile{{Name: AssetsFile, TargetPath: foreign, HadOriginal: false}}}
	jb, _ := json.MarshalIndent(journal, "", "  ")
	if err := os.WriteFile(filepath.Join(target, journalName), jb, 0o600); err != nil {
		t.Fatal(err)
	}
	// G92：越界路径 → 需人工确认，日志与全部材料保持原样，不访问外部。
	_, recoverErr := RecoverPending(target)
	if recoverErr == nil || !strings.Contains(recoverErr.Error(), "需人工确认") ||
		!strings.Contains(recoverErr.Error(), "工作区外") {
		t.Fatalf("越界路径日志应需人工确认: %v", recoverErr)
	}
	if _, statErr := os.Stat(filepath.Join(target, journalName)); statErr != nil {
		t.Fatal("日志必须保留（恢复材料）")
	}
	if data, _ := os.ReadFile(foreign); string(data) != "evil" {
		t.Fatal("工作区外文件不得被改动")
	}
	if _, statErr := os.Stat(filepath.Join(target, AssetsFile)); statErr != nil {
		t.Fatal("目标文件必须保留")
	}
}
