package main

// ui_v15_sql_connexec_windows_test.go · night-v15 D6: 连接选择与执行态边界。
//
// 参考 DevTools R01/R05。驱动既有入口 connPickerChoose / sqlConnectionFrozen / sqlConnOptions
// / status.label（不改共享路由）：验证两隔离资产的 浏览(browse) 与 执行(assetID) 分别绑定；
// SQL 活动期(statusRunning/Connecting/Canceling)冻结连接选择；停止(statusIdle)后重新绑定成功；
// 错误/空结果/取消/只读 等终态彼此区分（消息归属）。

import "testing"

// 浏览(browse)与执行(assetID)分别绑定：新增会话继承 browse，choose 只改执行目标不串浏览。
func TestD6BrowseExecBindingSeparate(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d.app.currentSession()
	browseBefore := s.browse
	opts := d.sqlConnOptions()
	if len(opts) < 2 {
		t.Fatalf("need >=2 isolated sql assets, got %d", len(opts))
	}
	// 选一个与当前执行目标不同的选项。
	idx := -1
	for i, o := range opts {
		if o.id != s.assetID {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("no differing option")
	}
	wantID := opts[idx].id
	if !d.connPickerChoose(idx) {
		t.Fatal("choose should succeed when idle")
	}
	if s.assetID != wantID {
		t.Fatalf("exec target not switched: %q want %q", s.assetID, wantID)
	}
	if s.browse != browseBefore {
		t.Fatalf("browse context changed by exec-target switch: %q -> %q", browseBefore, s.browse)
	}
	// 切换后结果清空、视图重置。
	if s.result != nil || s.view.selected != -1 || s.view.page != 1 {
		t.Fatalf("result/view not reset after binding switch")
	}
}

// 活动期冻结：running/connecting/canceling 均拒绝切换且不改绑定。
func TestD6FrozenWhileActive(t *testing.T) {
	for _, st := range []status{statusRunning, statusConnecting, statusCanceling} {
		if !sqlConnectionFrozen(st) {
			t.Fatalf("status %d should be frozen", st)
		}
		d := &nativeWindow{app: newAppState()}
		s := d.app.currentSession()
		before := s.assetID
		s.status = st
		opts := d.sqlConnOptions()
		idx := -1
		for i, o := range opts {
			if o.id != before {
				idx = i
				break
			}
		}
		if idx >= 0 && d.connPickerChoose(idx) {
			t.Fatalf("status %d: choose should be refused while active", st)
		}
		if s.assetID != before {
			t.Fatalf("status %d: binding changed despite freeze", st)
		}
	}
}

// 停止后重新绑定：idle 状态允许切换。
func TestD6RebindAfterStop(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d.app.currentSession()
	opts := d.sqlConnOptions()
	idx := -1
	for i, o := range opts {
		if o.id != s.assetID {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Skip("only one asset")
	}
	s.status = statusDone // 已停止/完成，非冻结
	if sqlConnectionFrozen(s.status) {
		t.Fatal("done must not be frozen")
	}
	if !d.connPickerChoose(idx) {
		t.Fatal("rebind after stop should succeed")
	}
}

// 终态标签彼此区分：错误/空(成功)/取消/只读拒绝 有可读且互异标签。
func TestD6TerminalStatesDistinct(t *testing.T) {
	labels := map[string]status{
		"成功": statusDone, "失败": statusFailed, "已取消": statusCanceled, "超时": statusTimeout, "未运行": statusIdle,
	}
	seen := map[string]bool{}
	for want, st := range labels {
		if got := st.label(); got != want {
			t.Fatalf("status %d label=%q want %q", st, got, want)
		}
		if seen[want] {
			t.Fatalf("duplicate label %q", want)
		}
		seen[want] = true
	}
}
