package main

// N01 D119/D120 · 底栏任务状态映射的可复跑验证。
// 校验 statusBarTask 覆盖全部运行态，且各态文案非空、互不相同（作为底栏矩阵的
// 可复现证据；截图因作者工具时机受限以文字矩阵补足）。

import "testing"

func TestNightStatusBarTaskMatrix(t *testing.T) {
	cases := []struct {
		st   status
		want string
	}{
		{statusIdle, "空闲"},
		{statusConnecting, "连接中"},
		{statusRunning, "查询执行中"},
		{statusCanceling, "正在取消查询"},
		{statusDone, "上次执行成功"},
		{statusFailed, "上次执行失败"},
		{statusCanceled, "上次已取消"},
		{statusTimeout, "上次超时"},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		got := statusBarTask(c.st)
		if got != c.want {
			t.Errorf("statusBarTask(%v)=%q want %q", c.st, got, c.want)
		}
		if got == "" || seen[got] {
			t.Errorf("状态文案为空或重复: %q", got)
		}
		seen[got] = true
	}
}
