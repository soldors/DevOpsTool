package main

// p1_ui_test.go · P1 UI 侧核心回归：OSC 7 解析、历史 ANSI 保留、终端主题与
// 新设置字段的迁移/默认值。

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestOSC7ParserFramedAndDecoded(t *testing.T) {
	sess := &sshSession{}
	sshTermGridInit(sess)
	// 分帧到达，中文与空格经百分号编码。
	sshTermFeedVT(sess, "\x1b]7;file://host/%E7%9B%AE%E5%BD%95%20")
	sshTermFeedVT(sess, "one\x07")
	if sess.termCWD != "/目录 one" {
		t.Fatalf("termCWD=%q", sess.termCWD)
	}
	// 非 OSC 7 忽略；超长 OSC 不污染。
	sshTermFeedVT(sess, "\x1b]0;title\x07")
	if sess.termCWD != "/目录 one" {
		t.Fatalf("non-OSC7 changed cwd: %q", sess.termCWD)
	}
	sshTermFeedVT(sess, "\x1b]7;file://host/"+strings.Repeat("a", 600)+"\x07")
	if sess.termCWD != "/目录 one" {
		t.Fatalf("oversized OSC changed cwd: %q", sess.termCWD)
	}
}

func TestTermHistoryPreservesANSICells(t *testing.T) {
	sess := &sshSession{scrollbackMax: 10}
	sshTermGridInit(sess)
	// 16 色、256 色、TrueColor 与属性保留。
	cells := []termCell{
		{ch: 'R', width: 1, fg: termIdx16(1), bg: termDefaultColor(), attr: termAttrBold},
		{ch: 'X', width: 1, fg: termIdx256(196), bg: termDefaultColor()},
		{ch: 'T', width: 1, fg: termRGB(12, 180, 90), bg: termDefaultColor(), attr: termAttrUnderline},
		{ch: ' ', width: 1, fg: termDefaultColor(), bg: termDefaultColor()},
		{ch: ' ', width: 1, fg: termDefaultColor(), bg: termDefaultColor()},
	}
	sshTermAppendHistoryCells(sess, cells, "RXT")
	sess.scrollBack = 100
	rows, _ := sshTermViewRows(sess, 3)
	if len(rows) == 0 || len(rows[0].cells) != 3 {
		t.Fatalf("history cells=%+v", rows)
	}
	if rows[0].cells[0].fg.kind != termColorIdx16 || rows[0].cells[1].fg.kind != termColorIdx256 ||
		rows[0].cells[2].fg.kind != termColorRGB {
		t.Fatalf("history colors lost: %+v", rows[0].cells)
	}
	if rows[0].cells[0].attr&termAttrBold == 0 || rows[0].cells[2].attr&termAttrUnderline == 0 {
		t.Fatal("history attributes lost")
	}
	// 上限按 scrollbackMax 回收。
	for i := 0; i < 20; i++ {
		sshTermAppendHistory(sess, "line")
	}
	if len(sess.scrollback) != 10 {
		t.Fatalf("scrollback len=%d", len(sess.scrollback))
	}
}

func TestSettingsSSHPageControls(t *testing.T) {
	d := nightPaintWindow()
	d.settingsDlg.working = defaultSettings()
	d.settingsModalSegment(settingsHit{id: "seg:termtheme:dracula"})
	d.settingsModalSegment(settingsHit{id: "seg:termfont:Consolas"})
	d.settingsModalSegment(settingsHit{id: "seg:termsize:17"})
	d.settingsModalSegment(settingsHit{id: "seg:cursor:bar"})
	d.settingsModalSegment(settingsHit{id: "seg:scrollback:20000"})
	d.settingsModalToggle("sshhighlight")
	w := d.settingsDlg.working
	if w.SSHTermTheme != "dracula" || w.SSHTermFont != "Consolas" || w.SSHTermFontSize != 17 ||
		w.SSHCursorStyle != "bar" || w.SSHScrollbackLines != 20000 || !w.SSHKeywordHighlight {
		t.Fatalf("settings working=%+v", w)
	}
	// 页面恢复默认。
	r := defaultSettingsForPage(3, w)
	if r.SSHTermTheme != "follow" || r.SSHTermFontSize != 13 || r.SSHCursorStyle != "block" ||
		r.SSHScrollbackLines != 10000 || r.SSHKeywordHighlight {
		t.Fatalf("reset=%+v", r)
	}
}

func TestSSHHostAgentAndJumpFields(t *testing.T) {
	f := &sshHostForm{authMode: sshAuthAgent}
	rows := sshHostModalRows(f)
	for _, row := range rows {
		if row == "password" || row == "keyPath" || row == "keyPass" {
			t.Fatalf("agent mode still exposes credential row: %v", rows)
		}
	}
	if got := sshHostFieldValue(&sshHostForm{jumpHostID: "jump-1"}, "jump"); got != "jump-1" {
		t.Fatalf("jump value=%q", got)
	}
	// 环路/最大跳数校验与 adapter 一致。
	hosts := []sshHost{{id: "a", JumpHostID: "b"}, {id: "b", JumpHostID: "a"}}
	if err := sshJumpChainValid(hosts, "target", "a"); err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("cycle err=%v", err)
	}
	hosts = []sshHost{{id: "h1"}, {id: "h2", JumpHostID: "h1"}, {id: "h3", JumpHostID: "h2"},
		{id: "h4", JumpHostID: "h3"}, {id: "h5", JumpHostID: "h4"}, {id: "h6", JumpHostID: "h5"}}
	if err := sshJumpChainValid(hosts, "target", "h6"); err == nil {
		t.Fatal("6-hop chain must be rejected")
	}
	if err := sshJumpChainValid(hosts[:5], "target", "h5"); err != nil {
		t.Fatalf("5-hop chain rejected: %v", err)
	}
	rec := sshHostRecord{ID: "x", JumpHostID: "jump-1"}
	data, err := json.Marshal(rec)
	if err != nil || !strings.Contains(string(data), `"jumpHostId":"jump-1"`) {
		t.Fatalf("json=%s err=%v", data, err)
	}
}

func TestSSHTermThemesAndSettingsDefaults(t *testing.T) {
	for _, name := range []string{"one-dark", "dracula", "tokyo-night", "solarized-dark", "light-classic"} {
		th := sshTermThemeFor(name, false)
		if th.Name != name || th.Bg == 0 || th.Fg == 0 {
			t.Fatalf("theme %s=%+v", name, th)
		}
	}
	if follow := sshTermThemeFor("follow", true); follow.Dark != true || follow.Bg != 0x161B23 {
		t.Fatalf("follow dark=%+v", follow)
	}
	if follow := sshTermThemeFor("", false); follow.Name != "follow" || follow.Dark {
		t.Fatalf("empty follow=%+v", follow)
	}
	// 旧配置（仅版本 2）迁移出新的 SSH 终端默认值。
	old := AppSettings{Version: 2}
	got := old.normalized()
	if got.SSHTermTheme != "follow" || got.SSHTermFontSize != 13 || got.SSHCursorStyle != "block" ||
		got.SSHScrollbackLines != 10000 || got.SSHKeywordHighlight {
		t.Fatalf("migrated=%+v", got)
	}
	// 越界值回退。
	bad := AppSettings{Version: 3, SSHTermTheme: "unknown", SSHTermFontSize: 99, SSHCursorStyle: "x", SSHScrollbackLines: 7}
	bad = bad.normalized()
	if bad.SSHTermTheme != "follow" || bad.SSHTermFontSize != 13 || bad.SSHCursorStyle != "block" || bad.SSHScrollbackLines != 10000 {
		t.Fatalf("bad normalized=%+v", bad)
	}
	// DirtyDiff 覆盖新增字段。
	a := defaultSettings()
	b := a
	b.SSHKeywordHighlight = true
	if !SettingsDirtyDiff(b, a) {
		t.Fatal("SSHKeywordHighlight not dirty")
	}
	b = a
	b.SSHScrollbackLines = 20000
	if !SettingsDirtyDiff(b, a) {
		t.Fatal("SSHScrollbackLines not dirty")
	}
	_ = core.NewID
	_ = time.Now
}
