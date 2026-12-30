package main

// zz_tracer_filters_windows_test.go · 高级过滤 / 仅慢错 / 耗时下拉回归。
//
// 覆盖真实动作分发（tracerDispatch）、FilterSpec 字段写入、当前列表即时生效、
// 快速搜索独立保留、清空/取消/应用语义，以及过滤变化不重启采集、不裁剪源数据。

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/tracer"
)

func tracerFilterEvent(id string, dur float64, isErr bool) tracer.TraceEvent {
	ev := msEvent(int64(len(id))+100, dur, "SELECT * FROM orders")
	ev.ID = id
	ev.DurationMS = dur
	ev.Slow = dur >= 500
	ev.Error = isErr
	ev.SQLID = "ABC123"
	ev.ClientHost = "10.0.0.8"
	if isErr {
		ev.Kind = tracer.KindError
	}
	return ev
}

func tracerFilterMenuKinds(d *nativeWindow) map[string]explorerMenuEntry {
	out := map[string]explorerMenuEntry{}
	for _, it := range d.explorerMenu.items {
		if it.kind != "" {
			out[it.kind] = it
		}
	}
	return out
}

// TestTracerFiltersSlowMenuLabels 仅慢/错为三选一，并即时影响当前列表。
func TestTracerFiltersSlowMenuLabels(t *testing.T) {
	d := tracerTestWindow(t)
	if got := d.tracerSlowLabel(); got != "全部" {
		t.Fatalf("初始仅慢/错文案=%q want 全部", got)
	}
	if !d.tracerDispatch(act("tracer-slow-toggle", "", 0)) {
		t.Fatal("tracer-slow-toggle 未处理")
	}
	if !d.explorerMenu.open {
		t.Fatal("仅慢/错未弹出分组菜单")
	}
	kinds := tracerFilterMenuKinds(d)
	for _, kind := range []string{"tracer-slow-all", "tracer-slow-only", "tracer-slow-error"} {
		if _, ok := kinds[kind]; !ok {
			t.Fatalf("仅慢/错菜单缺少 %s: %v", kind, kinds)
		}
	}

	eng := &fakeTracerEngine{started: 1}
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, eng)
	sess.ring.Append(
		tracerFilterEvent("fast", 120, false),
		tracerFilterEvent("slow", 900, false),
		tracerFilterEvent("err", 80, true),
	)
	dataLen, status := sess.ring.Len(), sess.status

	d.tracerDispatch(act("tracer-slow-only", "", 0))
	if !d.app.tracer.filter.SlowOnly || d.app.tracer.filter.ErrorOnly {
		t.Fatalf("仅慢状态错误: %+v", d.app.tracer.filter)
	}
	if got := d.tracerSlowLabel(); got != "仅慢" {
		t.Fatalf("仅慢文案=%q", got)
	}
	if got := len(d.tracerVisibleEvents()); got != 1 || d.tracerVisibleEvents()[0].ID != "slow" {
		t.Fatalf("仅慢列表=%d %+v", got, d.tracerVisibleEvents())
	}

	d.tracerDispatch(act("tracer-slow-error", "", 0))
	if d.app.tracer.filter.SlowOnly || !d.app.tracer.filter.ErrorOnly {
		t.Fatalf("仅错状态错误: %+v", d.app.tracer.filter)
	}
	if got := d.tracerSlowLabel(); got != "仅错" {
		t.Fatalf("仅错文案=%q", got)
	}
	if got := d.tracerVisibleEvents(); len(got) != 1 || got[0].ID != "err" {
		t.Fatalf("仅错列表=%+v", got)
	}

	d.tracerDispatch(act("tracer-slow-all", "", 0))
	if d.app.tracer.filter.SlowOnly || d.app.tracer.filter.ErrorOnly {
		t.Fatalf("全部状态错误: %+v", d.app.tracer.filter)
	}
	if got := d.tracerSlowLabel(); got != "全部" {
		t.Fatalf("全部文案=%q", got)
	}
	if got := len(d.tracerVisibleEvents()); got != 3 {
		t.Fatalf("全部列表=%d want 3", got)
	}
	if sess.ring.Len() != dataLen || sess.status != status {
		t.Fatalf("切换仅慢/错改动了源数据: len=%d/%d status=%v/%v", sess.ring.Len(), dataLen, sess.status, status)
	}
	if eng.started != 1 || eng.stopped != 0 {
		t.Fatalf("切换仅慢/错重启了采集: started=%d stopped=%d", eng.started, eng.stopped)
	}
}

// TestTracerFiltersAdvancedDispatchAndApply 高级分组菜单真实分发 + 应用语义。
func TestTracerFiltersAdvancedDispatchAndApply(t *testing.T) {
	d := tracerTestWindow(t)
	d.app.tracer.filter.Keyword = "orders" // 独立快速搜索
	if got := d.tracerAdvancedLabel(); got != "高级过滤" {
		t.Fatalf("初始高级文案=%q", got)
	}
	if !d.tracerDispatch(act("tracer-advanced", "", 0)) {
		t.Fatal("tracer-advanced 未处理")
	}
	if !d.app.tracer.advancedOpen || !d.explorerMenu.open {
		t.Fatal("高级过滤未弹出分组菜单")
	}
	kinds := tracerFilterMenuKinds(d)
	for _, kind := range []string{
		"tracer-adv-edit-db", "tracer-adv-edit-exdb", "tracer-adv-edit-schema",
		"tracer-adv-edit-app", "tracer-adv-edit-client", "tracer-adv-edit-login",
		"tracer-adv-edit-sqlid", "tracer-adv-duration", "tracer-adv-slow",
		"tracer-advanced-apply", "tracer-adv-clear", "tracer-advanced-cancel",
	} {
		if _, ok := kinds[kind]; !ok {
			t.Fatalf("高级菜单缺少 %s", kind)
		}
	}

	eng := &fakeTracerEngine{started: 1}
	sess := d.tracerSessionForTest(tracer.EngineMSSQL, eng)
	sess.ring.Append(
		tracerFilterEvent("fast", 120, false),
		tracerFilterEvent("slow", 900, false),
	)

	// 菜单真实分发：系统对象开关 / 耗时档位 / 慢错三选一。
	d.tracerDispatch(act("tracer-adv-toggle-system", "", 0))
	d.tracerDispatch(act("tracer-adv-dur-500", "", 0))
	d.tracerDispatch(act("tracer-adv-slow-only", "", 0))
	if !d.app.tracer.advancedDraft.ExcludeSystem ||
		d.app.tracer.advancedDraft.MinDurationMS != 500 ||
		!d.app.tracer.advancedDraft.SlowOnly {
		t.Fatalf("高级草稿分发结果错误: %+v", d.app.tracer.advancedDraft)
	}

	// 输入模态提交路径：字段写入统一走 tracerSetAdvancedField。
	if !d.tracerSetAdvancedField(tracerAdvDB, "Orders，Archive, orders;") {
		t.Fatal("包含数据库写入失败")
	}
	if !d.tracerSetAdvancedField(tracerAdvExclude, "tempdb、master") {
		t.Fatal("排除数据库写入失败")
	}
	if !d.tracerSetAdvancedField(tracerAdvApp, "WardApp.exe") ||
		!d.tracerSetAdvancedField(tracerAdvClient, "10.0.0.8") ||
		!d.tracerSetAdvancedField(tracerAdvLogin, "sa") ||
		!d.tracerSetAdvancedField(tracerAdvSQLID, "ABC123") {
		t.Fatal("文本字段写入失败")
	}
	if got := d.app.tracer.advancedDraft.Databases; len(got) != 2 || got[0] != "Orders" || got[1] != "Archive" {
		t.Fatalf("数据库列表解析=%v", got)
	}

	dataLen, status := sess.ring.Len(), sess.status
	d.tracerDispatch(act("tracer-advanced-apply", "", 0))
	f := d.app.tracer.filter
	if f.Keyword != "orders" {
		t.Fatalf("高级过滤覆盖了独立快速搜索: %q", f.Keyword)
	}
	if !f.SlowOnly || !f.ExcludeSystem || f.MinDurationMS != 500 || f.AppName != "WardApp.exe" ||
		f.ClientHost != "10.0.0.8" || f.Login != "sa" || f.SQLID != "ABC123" ||
		len(f.Databases) != 2 || len(f.ExcludeDBs) != 2 {
		t.Fatalf("应用后的 FilterSpec=%+v", f)
	}
	if got := d.tracerAdvancedLabel(); !strings.Contains(got, "高级过滤 · ") {
		t.Fatalf("高级文案未体现条件数: %q", got)
	}
	if got := d.tracerVisibleEvents(); len(got) != 1 || got[0].ID != "slow" {
		t.Fatalf("高级过滤未即时影响列表: visible=%+v filter=%+v events=%+v", got, d.app.tracer.filter, sess.ring.Snapshot())
	}
	if sess.ring.Len() != dataLen || sess.status != status || sess.impl != eng {
		t.Fatalf("应用高级过滤改动了采集/源数据")
	}
	if eng.started != 1 || eng.stopped != 0 {
		t.Fatalf("应用高级过滤重启了采集: started=%d stopped=%d", eng.started, eng.stopped)
	}

	// 清空：只清草稿，不立即影响已生效过滤；取消后仍保持原过滤。
	d.tracerDispatch(act("tracer-advanced", "", 0))
	d.tracerDispatch(act("tracer-adv-clear", "", 0))
	if got := tracerAdvancedCount(d.app.tracer.advancedDraft); got != 0 {
		t.Fatalf("清空后草稿条件数=%d", got)
	}
	if d.app.tracer.advancedDraft.Keyword != "orders" {
		t.Fatalf("清空草稿破坏了快速搜索关键字: %q", d.app.tracer.advancedDraft.Keyword)
	}
	d.tracerDispatch(act("tracer-advanced-cancel", "", 0))
	if d.app.tracer.filter.AppName != "WardApp.exe" || d.app.tracer.advancedOpen {
		t.Fatalf("取消后过滤被改动: %+v", d.app.tracer.filter)
	}
}

// TestTracerFiltersThresholdDropdown 耗时下拉修复：只改最小耗时，不联动慢阈值。
func TestTracerFiltersThresholdDropdown(t *testing.T) {
	d := tracerTestWindow(t)
	d.app.tracer.filter.MinDurationMS = 100
	d.app.tracer.filter.SlowMS = 1200

	if !d.tracerDispatch(act("tracer-threshold2", "", 0)) {
		t.Fatal("tracer-threshold2 未处理")
	}
	if !d.explorerMenu.open {
		t.Fatal("耗时下拉未打开")
	}
	checked := 0
	for _, it := range d.explorerMenu.items {
		if it.checked {
			checked++
		}
	}
	if checked != 1 {
		t.Fatalf("耗时下拉当前项标记数=%d want 1: %+v", checked, d.explorerMenu.items)
	}

	d.tracerDispatch(act("tracer-threshold-set", "", 500))
	if d.app.tracer.filter.MinDurationMS != 500 {
		t.Fatalf("最小耗时=%v want 500", d.app.tracer.filter.MinDurationMS)
	}
	if d.app.tracer.filter.SlowMS != 1200 {
		t.Fatalf("耗时下拉误改慢阈值: %v", d.app.tracer.filter.SlowMS)
	}
	d.tracerDispatch(act("tracer-threshold-set", "", 0))
	if d.app.tracer.filter.MinDurationMS != 0 {
		t.Fatalf("全部耗时未清零: %v", d.app.tracer.filter.MinDurationMS)
	}

	for _, tc := range []struct {
		in   string
		want float64
		ok   bool
	}{
		{"500", 500, true}, {"500ms", 500, true}, {"1s", 1000, true},
		{"1.5s", 1500, true}, {" 2 秒 ", 2000, true}, {"", 0, true}, {"abc", 0, false},
	} {
		got, ok := tracerParseMS(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("tracerParseMS(%q)=%v,%v want %v,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// TestTracerFiltersAdvancedFieldValidation 字段解析与非法输入保留原值。
func TestTracerFiltersAdvancedFieldValidation(t *testing.T) {
	d := tracerTestWindow(t)
	s := &d.app.tracer
	s.advancedDraft.SlowMS = 800
	if d.tracerSetAdvancedField(tracerAdvSlowMS, "oops") {
		t.Fatal("非法耗时被接受")
	}
	if s.advancedDraft.SlowMS != 800 {
		t.Fatalf("非法输入改动了阈值: %v", s.advancedDraft.SlowMS)
	}
	if !d.tracerSetAdvancedField(tracerAdvSchema, "  dbo  ") {
		t.Fatal("Schema 写入返回 false")
	}
	if s.advancedDraft.Schema != "dbo" {
		t.Fatalf("Schema 未 trim: %q", s.advancedDraft.Schema)
	}
	if got := tracerParseList("a,,b，A；"); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("列表去重/分隔解析=%v", got)
	}
	if got := tracerParseList(" ,，; "); got != nil {
		t.Fatalf("空列表应为 nil: %v", got)
	}
}

func TestTracerAdvancedModalConfirm(t *testing.T) {
	d := uiGateWindow(144, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app = newWorkbenchState()
	d.app.module = moduleTrace
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	defer d.closeModal()
	s := &d.app.tracer
	s.filter.Keyword = "orders"
	type entry struct{ action, value string }
	for _, tc := range []entry{
		{"edit-app", "Warehouse"}, {"edit-client", "PC1"}, {"edit-ip", "192.0.2.5"}, {"edit-db", "orders, archive"}, {"edit-exdb", "tempdb"}, {"edit-login", "tester"}, {"edit-schema", "dbo"}, {"edit-sqlid", "query1"}, {"edit-slowms", "2s"}, {"dur-custom", "0.5s"}, {"edit-app", ""},
	} {
		s.advancedDraft, s.advancedOpen = s.filter, true
		d.tracerDispatch(act("tracer-adv-"+tc.action, "", 0))
		m := d.modal
		if !m.open || m.edit == 0 || m.height != d.px(256) {
			t.Fatalf("%s dialog open=%v height=%d", tc.action, m.open, m.height)
		}
		local := tc.action == "edit-ip" || tc.action == "edit-client"
		if (d.traceLocalRect().Right > 0) != local {
			t.Fatalf("%s refresh button", tc.action)
		}
		submit := func(text string) {
			wapi.SendMessageW(m.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
			d.modalAccept()
		}
		if tc.action == "edit-ip" || tc.action == "edit-slowms" || tc.action == "dur-custom" {
			submit("invalid")
			if !d.modal.open || d.modal.inlineErr == "" || d.explorerMenu.open {
				t.Fatalf("%s invalid value did not stay in dialog", tc.action)
			}
		}
		submit(tc.value)
		if d.modal.open || s.advancedOpen || d.explorerMenu.open || s.filter.Keyword != "orders" {
			t.Fatalf("%s confirmation left popup open or changed search", tc.action)
		}
		if tc.action == "edit-app" && s.filter.AppName != tc.value {
			t.Fatal("app name not applied")
		}
	}
	f := s.filter
	if f.ClientHost != "PC1" || f.ClientIP != "192.0.2.5" || f.MinDurationMS != 500 || f.SlowMS != 2000 || f.Schema != "dbo" || f.Login != "tester" || f.SQLID != "query1" || len(f.Databases) != 2 || len(f.ExcludeDBs) != 1 {
		t.Fatalf("filters lost: %+v", f)
	}
}
