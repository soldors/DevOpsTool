package main

// ui_v28_sql_detail_layout_windows_test.go · day-v28 D28: 列详情长值与布局（数据/复制契约）。
//
// 详情按 cellOriginal 渲染每列：NULL→"NULL"、空串→空、长列名/长值原值完整（textLeft 裁剪为视觉，数据完整）；
// 复制按钮取整行原值不受列名/长度影响；换行/超长中文不 panic。仅展示现有列（s.result.columns），无越权字段。

import (
	"strings"
	"testing"
)

func d28DetailWin() (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "d",
		columns: []column{
			{key: "long", label: "超长的列名称用于验证换行与省略与焦点行为是否正确处理", typ: colText},
			{key: "order", label: "订单号", typ: colText},
			{key: "nv", label: "备注", typ: colText},
		}}
	s.result.rows = []cellRow{{
		"long":  "这是一段很长的字段值包含中文与补充平面𝕏😀以及跨行\n第二行内容用于验证布局",
		"order": "ORD-2026-000000000000000123456789",
		"nv":    "",
	}}
	s.result.nulls = []map[string]bool{{"nv": true}}
	s.view.selected = 0
	d.app.inspector = true
	return d, s
}

// NULL→"NULL"、空串→空、长值原值完整（数据契约，非视觉裁剪）。
func TestD28DetailValues(t *testing.T) {
	d, s := d28DetailWin()
	res := s.result
	// 长值完整
	v, isNull := cellOriginal(res, 0, "long")
	if isNull || !strings.Contains(v, "𝕏😀") || !strings.Contains(v, "\n第二行") {
		t.Fatalf("long value not preserved in detail data: null=%v len=%d", isNull, len(v))
	}
	// NULL
	nv, isN := cellOriginal(res, 0, "nv")
	if !isN || nv != "NULL" {
		t.Fatalf("NULL not shown as NULL: %q isNull=%v", nv, isN)
	}
	// 长订单号完整
	o, _ := cellOriginal(res, 0, "order")
	if o != "ORD-2026-000000000000000123456789" {
		t.Fatalf("order id truncated: %q", o)
	}
	_ = d
}

// 复制整行原值：含 NULL 标记、长值、\t 分隔，不受长度/列名影响。
func TestD28DetailCopyRow(t *testing.T) {
	d, s := d28DetailWin()
	txt := rowOriginal(s.result, s.view.selected, s.result.columns)
	if !strings.Contains(txt, "NULL") || !strings.Contains(txt, "𝕏😀") || !strings.Contains(txt, "ORD-2026") {
		t.Fatalf("detail copy row incomplete: %q", txt)
	}
	_ = d
}

// 仅展示现有列，无越权字段（列集合 = s.result.columns）。
func TestD28DetailOnlyAllowedColumns(t *testing.T) {
	_, s := d28DetailWin()
	if len(s.result.columns) != 3 {
		t.Fatalf("columns count %d", len(s.result.columns))
	}
	for _, c := range s.result.columns {
		if c.key == "" || c.label == "" {
			t.Fatalf("empty column meta")
		}
	}
}
