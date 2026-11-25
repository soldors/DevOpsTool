package main

// ui_v32_sql_ime_windows_test.go · v32 D32-02 IME 状态机（自绘输入域）(D3421–D3425)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32imeWin(t *testing.T, kind string) *nativeWindow {
	t.Helper()
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act(kind, "", 0), "字段")
	d.focusIndex = 0
	return d
}

// D3421: 组合开始后候选锚归当前输入字段（自绘搜索域）。
func TestV32IMECompositionAnchorBelongsToField(t *testing.T) {
	d := v32imeWin(t, "sql-obj-search")
	if got := d.inputTarget().field.kind; got != "sql-obj-search" {
		t.Fatalf("input target=%q want sql-obj-search", got)
	}
	if !d.beginInputComposition() {
		t.Fatalf("composition did not start on search field")
	}
	if d.ime.target.field.kind != "sql-obj-search" || d.ime.target.sqlID != d.sessionID() {
		t.Fatalf("composition target=%+v session=%d", d.ime.target, d.sessionID())
	}
	newComp, committed := imeCompose("", "zhong", "update")
	if committed != "" || newComp != "zhong" {
		t.Fatalf("update should only hold composition: comp=%q committed=%q", newComp, committed)
	}
}

// D3422: 输入域从搜索切到查找/筛选时组合归属随焦点切换。
func TestV32IMEComposeTargetSwitch(t *testing.T) {
	d := v32imeWin(t, "sql-obj-search")
	if !d.beginInputComposition() {
		t.Fatalf("search composition start failed")
	}
	d.applyIMECommit("甲")
	if d.app.sidebarFilter != "甲" {
		t.Fatalf("search commit wrong: %q", d.app.sidebarFilter)
	}
	// 切到查找输入
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-find-input", "", 0), "查找")
	d.focusIndex = 0
	if got := d.inputTarget().field.kind; got != "sql-find-input" {
		t.Fatalf("find target=%q", got)
	}
	if !d.beginInputComposition() {
		t.Fatalf("find composition start failed")
	}
	d.applyIMECommit("乙")
	if d.find.query != "乙" {
		t.Fatalf("find commit wrong: %q", d.find.query)
	}
	// 切到结果筛选
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("filter", "", 0), "筛选")
	d.focusIndex = 0
	if got := d.inputTarget().field.kind; got != "filter" {
		t.Fatalf("filter target=%q", got)
	}
	if !d.beginInputComposition() {
		t.Fatalf("filter composition start failed")
	}
	d.applyIMECommit("丙")
	if d.app.currentSession().view.filter != "丙" {
		t.Fatalf("filter commit wrong: %q", d.app.currentSession().view.filter)
	}
}

// D3423: 连续提交同一字符：同一事件只写一次，独立事件可合法重复。
func TestV32IMECommitDedupeVsRepeat(t *testing.T) {
	d := v32imeWin(t, "sql-obj-search")
	if !d.beginInputComposition() {
		t.Fatalf("start failed")
	}
	if !d.applyIMECommit("甲") {
		t.Fatalf("first commit rejected")
	}
	// 同一组合事件的重复投递：目标已消费 → 不再写入（去重）
	if d.applyIMECommit("甲") {
		t.Fatalf("duplicate event applied twice")
	}
	if d.app.sidebarFilter != "甲" {
		t.Fatalf("dedupe wrote extra: %q", d.app.sidebarFilter)
	}
	// 新组合事件 → 合法重复写入
	if !d.beginInputComposition() || !d.applyIMECommit("甲") {
		t.Fatalf("legit repeat rejected")
	}
	if d.app.sidebarFilter != "甲甲" {
		t.Fatalf("legit repeat lost: %q", d.app.sidebarFilter)
	}
}

// D3424: 取消或空提交后保留原输入，新字能正常输入。
func TestV32IMECancelKeepsDraftThenTypes(t *testing.T) {
	d := v32imeWin(t, "sql-obj-search")
	d.app.sidebarFilter = "原稿"
	d.beginInputComposition()
	d.ime.comp = "组合中"
	d.cancelInputComposition()
	if d.app.sidebarFilter != "原稿" {
		t.Fatalf("cancel changed draft: %q", d.app.sidebarFilter)
	}
	if d.ime.active || d.ime.comp != "" {
		t.Fatalf("cancel left composition state: %+v", d.ime)
	}
	// 空提交不写入
	if !d.beginInputComposition() {
		t.Fatalf("restart failed")
	}
	_, committed := imeCompose("", "", "commit")
	if committed != "" {
		t.Fatalf("empty commit produced text: %q", committed)
	}
	if !d.applyIMECommit("") {
		t.Logf("empty commit consumed without write")
	}
	if d.app.sidebarFilter != "原稿" {
		t.Fatalf("empty commit changed draft: %q", d.app.sidebarFilter)
	}
	// 新字正常输入
	if !d.beginInputComposition() || !d.applyIMECommit("新") {
		t.Fatalf("typing after cancel rejected")
	}
	if d.app.sidebarFilter != "原稿新" {
		t.Fatalf("typing after cancel lost: %q", d.app.sidebarFilter)
	}
}

// D3425: 组合中切模块/切标签/关窗清理，旧字符不串入。
func TestV32IMEComposeCleanupOnSwitch(t *testing.T) {
	d := v32imeWin(t, "sql-obj-search")
	d.beginInputComposition()
	d.ime.comp = "组合中"
	d.switchModule(moduleAssets)
	if d.ime.active || d.ime.comp != "" {
		t.Fatalf("module switch did not clear composition: %+v", d.ime)
	}
	d.switchModule(moduleSQL)
	d.beginInputComposition()
	d.ime.comp = "另一个"
	d.cycleTab(1)
	if d.ime.active || d.ime.comp != "" {
		t.Fatalf("tab switch did not clear composition")
	}
	d.beginInputComposition()
	d.cancelInputComposition()
	if d.ime.active {
		t.Fatalf("close cleanup left active composition")
	}
	// 旧字符不写入字段
	if d.app.sidebarFilter != "" {
		t.Fatalf("stale composition leaked: %q", d.app.sidebarFilter)
	}
}
