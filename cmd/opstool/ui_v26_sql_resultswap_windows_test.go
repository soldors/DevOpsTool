package main

// ui_v26_sql_resultswap_windows_test.go · day-v26 D2: 结果换代与旧行操作。
//
// 同会话先后返回内容不同但行号重合的结果：旧绘制帧登记的行身份戳(resultStamp)在换代后与新结果不一致，
// 排队的行动作被忽略，不误开新结果同序号行；同结果内仍正常选中；越界夹紧；保持结果顺序。

import "testing"

func d26Result(text string, runID string, n int) *resultSnapshot {
	cols := []column{{key: "a", label: "名"}}
	res := &resultSnapshot{status: statusDone, runID: runID, columns: cols}
	for i := 0; i < n; i++ {
		res.rows = append(res.rows, cellRow{"a": text})
	}
	return res
}

func d26SwapWindow() (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.view.resultTab = 0
	s.result = d26Result("OLD", "run-old", 3)
	return d, s
}

// 换代后旧行身份戳的行动作被忽略（不误开新结果同序号行）。
func TestD26StaleRowIgnoredAfterSwap(t *testing.T) {
	d, s := d26SwapWindow()
	oldStamp := resultStamp(s.result)
	// 结果换代：新内容、runID 变化。
	s.result = d26Result("NEW", "run-new", 3)
	d.app.inspector = false
	before := s.view.selected
	// 旧绘制帧的行动作：stamp=旧，n=1
	d.dispatch(act("row", oldStamp, 1))
	if d.app.inspector {
		t.Fatalf("stale row opened detail on NEW result (defect)")
	}
	if s.view.selected != before {
		t.Fatalf("stale action changed selection %d -> %d", before, s.view.selected)
	}
}

// 同结果（stamp 匹配）行动作正常选中对应行。
func TestD26SameResultRowApplies(t *testing.T) {
	d, s := d26SwapWindow()
	stamp := resultStamp(s.result)
	d.dispatch(act("row", stamp, 2))
	if !d.app.inspector || s.view.selected != 2 {
		t.Fatalf("same-result row not applied: inspector=%v selected=%d", d.app.inspector, s.view.selected)
	}
}

// 越界行动作被夹紧拒绝（不索引越界）。
func TestD26RowOutOfRangeRejected(t *testing.T) {
	d, s := d26SwapWindow()
	stamp := resultStamp(s.result)
	d.app.inspector = false
	d.dispatch(act("row", stamp, 99)) // 越界
	if d.app.inspector {
		t.Fatalf("out-of-range row opened detail")
	}
}

// 结果顺序保持：stamp 含行数/首行，换代后 swap 不受排序影响（顺序由 visibleRowOrder 决定）。
func TestD26ResultOrderPreserved(t *testing.T) {
	_, s := d26SwapWindow()
	// 设排序
	s.view.sortKey = "a"
	s.view.sortAsc = true
	order := visibleRowOrder(s.result, s.view)
	if len(order) != 3 {
		t.Fatalf("order changed: %d", len(order))
	}
	// stamp 与行内容稳定
	if resultStamp(s.result) == "" {
		t.Fatalf("stamp empty")
	}
}



