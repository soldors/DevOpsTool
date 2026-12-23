package main

// v12 补全收尾：命中区间、宽度、垂直间隙。

import (
	"testing"

	"opstool/internal/core/sqltext"
)

func TestV12MatchRanges(t *testing.T) {
	cases := []struct {
		label, prefix string
		want          [][2]int
	}{
		{"biz_visit_info", "biz_vis", [][2]int{{0, 7}}},
		{"VISIT_NO", "vis", [][2]int{{0, 3}}},
		{"return_visit", "visit", [][2]int{{7, 12}}},
		{"visit_no", "xyz", nil},
	}
	for _, tc := range cases {
		got := computeMatchRanges(tc.label, tc.prefix)
		if len(got) != len(tc.want) {
			t.Fatalf("%s/%s ranges=%v want %v", tc.label, tc.prefix, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s/%s ranges=%v want %v", tc.label, tc.prefix, got, tc.want)
			}
		}
	}
}

func TestV12PopupWidthFitsMeta(t *testing.T) {
	d, _, _ := completionTestWindow(t)
	rows := []compRow{
		{label: "visit_no", meta: "varchar NOT NULL", kind: sqltext.CompletionColumn},
		{label: "visit_times", meta: "int NOT NULL", kind: sqltext.CompletionColumn},
	}
	d.openCompletionPopup(rows, 200, 200, 21, 0, true)
	if !d.completionPopup.open {
		t.Skip("弹窗无窗口环境")
	}
	w := d.completionPopup.rect.Right - d.completionPopup.rect.Left
	if w < d.px(300) {
		t.Fatalf("弹窗宽度不足: %d", w)
	}
	dc, _, _ := procGetDC.Call(d.hwnd)
	defer procReleaseDC.Call(d.hwnd, dc)
	need := d.px(4+8+16+8) + textWidth(dc, d.painter.tableMono, "visit_no") + d.px(16) +
		textWidth(dc, d.painter.status, "varchar NOT NULL") + d.px(18)
	if need > d.px(480) {
		need = d.px(480)
	}
	if w < need {
		t.Fatalf("元信息被截断: width=%d need=%d", w, need)
	}
	d.dismissSQLCompletion()
}
