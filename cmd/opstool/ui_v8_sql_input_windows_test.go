package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV805IMECommitOwnsInputAndConsumesOnce(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.hits.addFocus(wapi.RECT{}, act("sql-obj-search", "", 0), "对象搜索")
	d.hits.addFocus(wapi.RECT{}, act("filter", "", 0), "结果筛选")
	d.focusIndex = 0
	if !d.beginInputComposition() || !d.applyIMECommit("中文") || d.applyIMECommit("中文") {
		t.Fatal("original target did not receive exactly one commit")
	}
	d.beginInputComposition()
	d.focusIndex = 1
	if d.applyIMECommit("旧输入") || d.app.sidebarFilter != "中文" || d.app.currentSession().view.filter != "" {
		t.Fatal("commit reached another control")
	}
	d.focusIndex = 0
	d.beginInputComposition()
	d.app.active = 1
	if d.applyIMECommit("另一标签") {
		t.Fatal("commit survived a session change")
	}
}

func TestV805OrdinaryRepeatedCharsAndSurrogates(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.hits.addFocus(wapi.RECT{}, act("sql-obj-search", "", 0), "对象搜索")
	d.focusIndex = 0
	d.ime.echo = []uint16{'a'}
	d.handleIME(wmImeChar, 'a', 0)
	for _, key := range []uintptr{'a', 'a', 0xD83D, 0xDE80} {
		if !d.onChar(key) {
			t.Fatal("expected the input to be consumed")
		}
	}
	if got := d.app.sidebarFilter; got != "aa🚀" {
		t.Fatalf("normal input corrupt or lost: %q", got)
	}
	d.beginInputComposition()
	d.cancelInputComposition()
	if d.applyIMECommit("已取消") {
		t.Fatal("commit after cancel")
	}
}
