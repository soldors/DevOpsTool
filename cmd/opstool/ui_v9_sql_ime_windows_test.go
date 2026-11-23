package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV901DecodeIMEText(t *testing.T) {
	for _, tc := range []struct {
		units []uint16
		want  string
	}{
		{nil, ""},
		{[]uint16{'中', 0xD83D, 0xDE80, '２', 0xFFFD, 0}, "中🚀２�"},
		{[]uint16{'中', 0xD83D}, ""},
		{[]uint16{0xDE80}, ""},
		{[]uint16{0xD83D, 'a'}, ""},
	} {
		if got := decodeIMEText(tc.units); got != tc.want {
			t.Fatalf("decode(%x) = %q, want %q", tc.units, got, tc.want)
		}
	}
}

func TestV901SequentialIMECommitsAndEmptyResult(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.hits.addFocus(wapi.RECT{}, act("sql-obj-search", "", 0), "对象搜索")
	d.focusIndex = 0
	d.app.sidebarFilter = "订单"
	d.beginInputComposition()
	d.ime.comp = "ni"
	if d.applyIMECommit("") || d.app.sidebarFilter != "订单" {
		t.Fatal("empty commit replaced the existing text")
	}
	for _, text := range []string{"你好", "世界", "界"} {
		if !d.beginInputComposition() || !d.applyIMECommit(text) {
			t.Fatalf("valid commit was dropped: %q", text)
		}
	}
	if got := d.app.sidebarFilter; got != "订单你好世界界" {
		t.Fatalf("unexpected draft content: %q", got)
	}
}
