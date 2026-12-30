package main

// timeout_unlimited_windows_test.go · 执行超时「不限」选项的 UI 与执行链路回归。
//
// 覆盖：下拉项存在、选择后状态/设置/文案一致、设置页往返、执行请求带 NoTimeout。

import (
	"testing"

	"opstool/internal/core"
	coreexec "opstool/internal/core/exec"
)

// ① 工具栏超时下拉必须同时提供 30/60/300 与「不限」。
func TestTimeoutPopupOffersUnlimited(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	items := d.toolPopupItems("timeout")
	if len(items) != 4 {
		t.Fatalf("timeout items=%d want 4: %+v", len(items), items)
	}
	var has30, has60, has300, hasUnlimited bool
	for _, it := range items {
		switch it.value {
		case "30":
			has30 = true
		case "60":
			has60 = true
		case "300":
			has300 = true
		case "-1":
			hasUnlimited = it.title == timeoutUnlimitedLabel
		}
	}
	if !has30 || !has60 || !has300 || !hasUnlimited {
		t.Fatalf("timeout popup missing options: %+v", items)
	}
}

// ② 选择「不限」：运行时投影、设置、持久化值、勾选态与文案一致。
func TestTimeoutUnlimitedSelectionPersists(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	// 隔离写盘：测试绝不触碰真实 %AppData% 配置。
	prevPersist := settingsPersist
	settingsPersist = func(string, AppSettings) error { return nil }
	t.Cleanup(func() { settingsPersist = prevPersist })
	d.app.settings.TimeoutSec = 30
	d.app.sqlTimeoutSec = 30

	d.chooseTimeoutItem("-1")

	if d.app.settings.TimeoutSec != -1 || d.app.sqlTimeoutSec != -1 {
		t.Fatalf("unlimited not applied: settings=%d runtime=%d",
			d.app.settings.TimeoutSec, d.app.sqlTimeoutSec)
	}
	if !d.queryTimeoutUnlimited() {
		t.Fatal("queryTimeoutUnlimited must be true after selecting 不限")
	}
	if got := timeoutLabelForSec(d.appSettingsTimeoutSec()); got != timeoutUnlimitedLabel {
		t.Fatalf("toolbar label=%q want %q", got, timeoutUnlimitedLabel)
	}
	// 再次打开下拉时「不限」应处于勾选态。
	for _, it := range d.toolPopupItems("timeout") {
		if it.value == "-1" && !it.checked {
			t.Fatal("unlimited item must be checked after selection")
		}
	}
	// 设置持久化后仍保留「不限」语义（normalized 不得把它重置回 30）。
	if got := d.app.settings.normalized().TimeoutSec; got != -1 {
		t.Fatalf("normalized() reset unlimited to %d", got)
	}
	// 选回具体秒数可用。
	d.chooseTimeoutItem("60")
	if d.app.settings.TimeoutSec != 60 || d.queryTimeoutUnlimited() {
		t.Fatalf("switching back failed: %d", d.app.settings.TimeoutSec)
	}
}

// ③ 超时 → 时长映射：不限为负、未设置为默认、显式保留。
func TestQueryTimeoutMapping(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })

	d.app.settings.TimeoutSec = -1
	if got := d.queryTimeout(); got >= 0 {
		t.Fatalf("unlimited queryTimeout=%v must be negative", got)
	}
	d.app.settings.TimeoutSec = 60
	if got := d.queryTimeout(); got.Seconds() != 60 {
		t.Fatalf("60s mapping=%v", got)
	}
	d.app.settings.TimeoutSec = 0
	if got := d.settingsTimeoutSeconds(); got != 30 {
		t.Fatalf("unset must fall back to 30s, got %d", got)
	}
}

// ④ 设置页文案：检查器「查询超时」必须显示「不限」。
func TestInspectorTimeoutLabelUnlimited(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings.TimeoutSec = -1
	if got := d.inspectorQueryTimeoutLabel(); got != timeoutUnlimitedLabel {
		t.Fatalf("inspector label=%q want %q", got, timeoutUnlimitedLabel)
	}
	d.app.settings.TimeoutSec = 120
	if got := d.inspectorQueryTimeoutLabel(); got != "120 s" {
		t.Fatalf("inspector label=%q want 120 s", got)
	}
}

// ⑤ 执行链路：选择「不限」时提交给执行服务的请求必须带 NoTimeout 且不带截止时间。
func TestSubmitLiveQueryCarriesNoTimeout(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings.TimeoutSec = -1
	d.app.sqlTimeoutSec = -1
	d.app.module = moduleSQL

	var got coreexec.Request
	s.id = 7

	got = d.liveQueryRequest(s, core.Target{Driver: core.DriverPostgres, Host: "localhost", Database: "d"}, "SELECT 1")

	if !got.NoTimeout {
		t.Fatal("request must carry NoTimeout=true when 不限 is selected")
	}
	if got.Timeout != 0 {
		t.Fatalf("request timeout=%v want 0 (no deadline)", got.Timeout)
	}
	// 切回具体秒数后必须恢复正常超时。
	d.app.settings.TimeoutSec = 45
	got = d.liveQueryRequest(s, core.Target{Driver: core.DriverPostgres, Host: "localhost", Database: "d"}, "SELECT 2")
	if got.NoTimeout {
		t.Fatal("NoTimeout must be cleared after switching back")
	}
	if got.Timeout != 45*1e9 {
		t.Fatalf("request timeout=%v want 45s", got.Timeout)
	}
}

// chooseTimeoutItem 打开超时下拉并选中指定 value 的项（走真实选择路径）。
func (d *nativeWindow) chooseTimeoutItem(value string) {
	items := d.toolPopupItems("timeout")
	d.toolPopup = toolPopup{open: true, kind: "timeout", items: items, hover: -1, focus: -1}
	for i, it := range items {
		if it.value == value {
			d.toolPopupChoose(i)
			return
		}
	}
}

// ⑥ 设置页「执行超时」分段同样提供「不限」，选择后草稿为 -1（不得退化成 30）。
func TestSettingsTimeoutSegmentOffersUnlimited(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	prevPersist := settingsPersist
	settingsPersist = func(string, AppSettings) error { return nil }
	t.Cleanup(func() { settingsPersist = prevPersist })
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings}

	d.settingsModalSegment(settingsHit{id: "set:timeout:-1"})
	if got := d.settingsDlg.working.TimeoutSec; got != -1 {
		t.Fatalf("settings page unlimited = %d, want -1", got)
	}
	// 应用后运行时投影与执行请求都要变成不限。
	d.app.settings = d.settingsDlg.working.normalized()
	d.app.sqlTimeoutSec = d.app.settings.TimeoutSec
	if !d.queryTimeoutUnlimited() {
		t.Fatal("applying 不限 from settings must enable unlimited execution")
	}
	req := d.liveQueryRequest(&session{id: 3}, core.Target{Driver: core.DriverPostgres}, "SELECT 1")
	if !req.NoTimeout || req.Timeout != 0 {
		t.Fatalf("request after settings apply: NoTimeout=%v timeout=%v", req.NoTimeout, req.Timeout)
	}
	// 其它选项仍按秒数生效。
	d.settingsModalSegment(settingsHit{id: "set:timeout:120"})
	if got := d.settingsDlg.working.TimeoutSec; got != 120 {
		t.Fatalf("settings page 120s = %d", got)
	}
}
