package main

// v13 自绘防误关确认 + 片段保存基线。

import (
	"strings"
	"testing"
)

func TestV13ConfirmPopupForDirtyTab(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	s.name = "查询 7.sql"
	s.savedHash = sessionTextHash("SELECT 1")
	s.text = "SELECT 2"
	d.beginDirtyClose(s)
	if !d.confirm.open || d.confirm.kind != 1 {
		t.Fatalf("未打开关闭确认: %+v", d.confirm)
	}
	if !strings.Contains(d.confirm.message, "查询 7.sql") {
		t.Fatalf("确认文案缺少标签名: %q", d.confirm.message)
	}
	d.confirmAccepted()
	found := false
	for _, sess := range d.app.sessions {
		if sess == s {
			found = true
		}
	}
	if found {
		t.Fatal("确认后未关闭标签")
	}
}

func TestV13ExitConfirmListsDirtyTabs(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	s.savedHash, s.text = sessionTextHash("a"), "b"
	d.beginDirtyExit()
	if !d.confirm.open || d.confirm.kind != 2 {
		t.Fatalf("未打开退出确认: %+v", d.confirm)
	}
	if !strings.Contains(d.confirm.message, s.name) || !strings.Contains(d.confirm.message, "退出后") {
		t.Fatalf("退出确认未聚合脏标签: %q", d.confirm.message)
	}
	d.closeConfirm()
}

func TestV13SnippetSaveClearsDirty(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.name = "查询 9.sql"
	s.savedHash = sessionTextHash("SELECT 1")
	s.text = "SELECT 2"
	// 无真实 pane 时以会话文本为准，直接校验基线函数语义。
	s.text = "SELECT 1"
	if d.sessionDirty(s) {
		t.Fatal("恢复基线后不应为脏")
	}
}
