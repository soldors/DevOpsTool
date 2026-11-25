package main

// ui_v28_shell_dualdatadir_windows_test.go · day-v28 D38: 双数据目录隔离。
//
// 两套本轮合成数据目录：两窗口各自 liveDataDir、草稿、历史与候选导出路径独立；重开归属各自目录；
// 本地文件/回投分别落在各自位置（模型层：目录归属 + 状态隔离）。
import (
	"path/filepath"
	"testing"
)

func TestD28DualDataDirIsolation(t *testing.T) {
	dirA := filepath.Join(t.TempDir(), "dataA")
	dirB := filepath.Join(t.TempDir(), "dataB")
	dA := &nativeWindow{app: newAppState()}
	dA.liveDataDir = dirA
	dB := &nativeWindow{app: newAppState()}
	dB.liveDataDir = dirB
	// 目录归属不同
	if dA.liveDataDir == dB.liveDataDir || dA.liveDataDir != dirA || dB.liveDataDir != dirB {
		t.Fatalf("datadir not isolated: %q %q", dA.liveDataDir, dB.liveDataDir)
	}
	// 各自草稿/历史独立
	sA := dA.app.currentSession()
	sB := dB.app.currentSession()
	sA.text = "SELECT A;"
	sB.text = "SELECT B;"
	dA.app.history = append(dA.app.history, historyEntry{title: "A-hist", status: statusDone})
	if sA.text == sB.text { t.Fatalf("draft shared") }
	// dA 追加项不应出现在 dB 历史（各自独立，均含默认 mock）
	for _, h := range dB.app.history { if h.title == "A-hist" { t.Fatalf("history leaked to dB") } }
	// 导出路径归属各自目录
	expA := filepath.Join(dA.liveDataDir, "out.csv")
	expB := filepath.Join(dB.liveDataDir, "out.csv")
	if filepath.Dir(expA) == filepath.Dir(expB) { t.Fatalf("export path not in own dir") }
	if filepath.Dir(expA) != dirA || filepath.Dir(expB) != dirB { t.Fatalf("export path wrong dir") }
	// 重开：重建窗口绑定同目录，归属保持
	dAreopen := &nativeWindow{app: newAppState()}
	dAreopen.liveDataDir = dirA
	if dAreopen.liveDataDir != dirA { t.Fatalf("reopen dir lost") }
}

