package main

// ui_v32_sql_origval_windows_test.go · v32 D32-03 原值复制 (D3461–D3464)
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32ovWin(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "r",
		columns: []column{
			{key: "nul", label: "空值"},
			{key: "empty", label: "空串"},
			{key: "long", label: "长中文"},
			{key: "amt", label: "金额"},
		}}
	s.result.rows = []cellRow{{
		"nul":   "",
		"empty": "",
		"long":  "订单-华东-主实例-超长中文名称用于不截断验证-𝕏😀",
		"amt":   "12345678901234567890.123456789",
	}}
	s.result.nulls = []map[string]bool{{"nul": true}}
	s.view.selected = 0
	return d, s
}

// D3461: 区分 NULL、空串、长中文与高精度值的显示与原值。
func TestV32OriginalValueKinds(t *testing.T) {
	_, s := v32ovWin(t)
	// NULL：显示 NULL，原值标记为空
	// 网格显示空(占位由绘制层用 muted 呈现)，原值接口用 NULL 标记
	if disp := cellText(s.result, 0, "nul"); disp != "" {
		t.Fatalf("null grid text=%q want empty", disp)
	}
	orig, origNull := cellOriginal(s.result, 0, "nul")
	if !origNull || orig != "NULL" {
		t.Fatalf("null original=%q flag=%v", orig, origNull)
	}
	// 空串：显示空，原值空且非 NULL
	disp2 := cellText(s.result, 0, "empty")
	if disp2 != "" {
		t.Fatalf("empty display=%q", disp2)
	}
	// 长中文：完整不截断
	long, isNull3 := cellOriginal(s.result, 0, "long")
	if isNull3 || !strings.Contains(long, "𝕏😀") || len(long) < 30 {
		t.Fatalf("long original truncated: %q", long)
	}
	// 高精度：逐字符保留
	amt, _ := cellOriginal(s.result, 0, "amt")
	if amt != "12345678901234567890.123456789" {
		t.Fatalf("high precision altered: %q", amt)
	}
	// 一行原值(TSV)覆盖四列且顺序与列一致
	row := rowOriginal(s.result, 0, s.result.columns)
	parts := strings.Split(row, "\t")
	if len(parts) != 4 {
		t.Fatalf("row parts=%d want 4: %q", len(parts), row)
	}
	if parts[0] != "NULL" || parts[1] != "" {
		t.Fatalf("row null/empty wrong: %q", row)
	}
}

// D3462: 长值含换行/制表时核对真实输出与不截断。
func TestV32MultilineTabValue(t *testing.T) {
	_, s := v32ovWin(t)
	s.result.rows[0]["long"] = "第一行\n第二行\t列后"
	v, isNull := cellOriginal(s.result, 0, "long")
	if isNull || v != "第一行\n第二行\t列后" {
		t.Fatalf("multiline value altered: %q", v)
	}
	row := rowOriginal(s.result, 0, s.result.columns)
	if !strings.Contains(row, "第一行\n第二行") {
		t.Fatalf("row lost newline: %q", row)
	}
}

// D3463: 注入剪贴板失败后提示并可立即重试一次写入。
func TestV32ClipboardFailThenRetry(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	d, _ := v32ovWin(t)
	clipboardWriter = func(owner uintptr, text string) bool { return false }
	if d.copyResultRowAction() {
		t.Fatalf("copy should fail")
	}
	if !strings.Contains(d.app.toast, "复制") {
		t.Fatalf("no clipboard failure toast: %q", d.app.toast)
	}
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; return true }
	if !d.copyResultRowAction() || writes != 1 {
		t.Fatalf("retry writes=%d", writes)
	}
}

// D3464: 多标签旧点击与新结果交错的复制不得跨会话。
func TestV32InterleavedTabsCopyNoCross(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	var got string
	clipboardWriter = func(owner uintptr, text string) bool { got = text; return true }
	d, s1 := v32ovWin(t)
	s2 := &session{id: 902, name: "b", assetID: "orders-prod", view: defaultView()}
	s2.view.resultTab = 0
	s2.result = &resultSnapshot{status: statusDone, runID: "r2",
		columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "会话二"}}}
	s2.result.nulls = []map[string]bool{{}}
	d.app.sessions = append(d.app.sessions, s2)
	// 会话1 复制
	d.app.active = 0
	s1.view.selected = 0
	if !d.copyResultRowAction() || !strings.Contains(got, "订单-华东") {
		t.Fatalf("session1 copy wrong: %q", got)
	}
	// 会话1 旧结果被新结果替换（模拟新结果到达）
	s1.result = &resultSnapshot{status: statusDone, runID: "r3",
		columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "会话一新"}}}
	s1.result.nulls = []map[string]bool{{}}
	// 切到会话2并复制：必须得到会话二数据
	d.app.active = len(d.app.sessions) - 1
	s2.view.selected = 0
	if !d.copyResultRowAction() || got != "会话二" {
		t.Fatalf("session2 copy crossed: %q", got)
	}
	// 回到会话1 复制：必须得到新结果而非旧/会话二
	d.app.active = 0
	s1.view.selected = 0
	if !d.copyResultRowAction() || got != "会话一新" {
		t.Fatalf("session1 new-result copy wrong: %q", got)
	}
}


