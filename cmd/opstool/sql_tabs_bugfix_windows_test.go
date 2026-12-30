package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func newSQLTabBatchFixture(t *testing.T) (*nativeWindow, []*session) {
	t.Helper()
	d, _ := polishModalWindow(t)
	d.app.module = moduleSQL
	mk := func(id int, name, text string) *session {
		s := &session{id: id, name: name, text: text, view: defaultView()}
		s.savedHash = sessionTextHash(text)
		return s
	}
	s1 := mk(1, "未保存脚本 A.sql", "SELECT 1")
	s1.text += "\n-- edited"
	s2 := mk(2, "未保存脚本 B.sql", "SELECT 2")
	s2.text += "\n-- edited"
	s3 := mk(3, "未提交网格.sql", "SELECT 3")
	s3.gridEdit = &gridEditState{changes: map[gridEditCell]gridEditValue{{row: 0, column: 0}: {text: "staged"}}}
	s4 := mk(4, "干净标签.sql", "SELECT 4")
	s5 := mk(5, "运行中的查询.sql", "SELECT 5")
	s5.runID = "run-batch-1"
	s5.running = true
	s5.status = statusRunning
	d.app.sessions = []*session{s1, s2, s3, s4, s5}
	d.app.active = 0
	d.app.nextID = 100
	d.app.runningSession = s5.id
	return d, d.app.sessions
}

func chooseSQLTabMenu(t *testing.T, d *nativeWindow, choice string) {
	t.Helper()
	d.showTabContextMenu(0, 0)
	cb := d.explorerMenu.onChoose
	if cb == nil {
		t.Fatal("showTabContextMenu did not install onChoose")
	}
	d.closeContextMenu()
	start := time.Now()
	cb(choice)
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("%s took %v (possible infinite loop)", choice, elapsed)
	}
}

func TestSQLTabBatchCloseDirtyNoInfiniteLoopAndSingleConfirm(t *testing.T) {
	for _, tc := range []struct {
		name      string
		choice    string
		active    int
		wantKeep  []int
		wantCount int
	}{
		{name: "close-all", choice: "tab-close-all", active: 0, wantCount: 0},
		{name: "close-others", choice: "tab-close-others", active: 0, wantKeep: []int{1}, wantCount: 1},
		{name: "close-right", choice: "tab-close-right", active: 1, wantKeep: []int{1, 2}, wantCount: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, originals := newSQLTabBatchFixture(t)
			d.app.active = tc.active
			run := originals[4]
			chooseSQLTabMenu(t, d, tc.choice)
			if !d.confirm.open {
				t.Fatal("dirty batch close did not open an aggregate confirmation")
			}
			if len(d.app.sessions) != len(originals) || d.app.sessions[0] != originals[0] || d.app.sessions[4] != originals[4] {
				t.Fatal("sessions changed before confirmation")
			}
			if !strings.Contains(d.confirm.message, "未保存") || !strings.Contains(d.confirm.message, "取消") {
				t.Fatalf("aggregate confirmation text missing risk description: %q", d.confirm.message)
			}
			d.confirmAccepted()
			if d.confirm.open {
				t.Fatal("confirmation remained open after confirmAccepted")
			}
			if len(d.app.sessions) != tc.wantCount {
				t.Fatalf("after %s: sessions=%d want %d", tc.name, len(d.app.sessions), tc.wantCount)
			}
			got := make([]int, 0, len(d.app.sessions))
			for _, s := range d.app.sessions {
				got = append(got, s.id)
			}
			if len(got) != len(tc.wantKeep) {
				t.Fatalf("after %s kept IDs=%v want=%v", tc.name, got, tc.wantKeep)
			}
			for i := range got {
				if got[i] != tc.wantKeep[i] {
					t.Fatalf("after %s kept IDs=%v want=%v", tc.name, got, tc.wantKeep)
				}
			}
			if tc.choice == "tab-close-all" {
				if run.runID != "" || run.running || run.closeAfterRun {
					t.Fatalf("running query not aborted after confirmed batch close: %+v", run)
				}
			}
		})
	}
	// All-clean idle tabs: no confirmation, cleared directly.
	d, _ := polishModalWindow(t)
	d.app.module = moduleSQL
	d.app.sessions = nil
	d.app.nextID = 1
	for i := 1; i <= 3; i++ {
		s := &session{id: i, name: fmt.Sprintf("干净 %d.sql", i), text: "SELECT 1", view: defaultView()}
		s.savedHash = sessionTextHash(s.text)
		d.app.sessions = append(d.app.sessions, s)
	}
	d.app.active = 0
	chooseSQLTabMenu(t, d, "tab-close-all")
	if d.confirm.open || len(d.app.sessions) != 0 {
		t.Fatalf("clean close-all should clear directly without confirm: open=%v sessions=%d", d.confirm.open, len(d.app.sessions))
	}
}

func newSQLTabOverflowFixture(t *testing.T) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	d.painter.release()
	d.painter = newNativePainter(96, newTheme(false))
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.theme = newTheme(false)
	for i := 0; i < 10; i++ {
		s := &session{id: d.app.nextID, name: fmt.Sprintf("超长查询标签名称用于溢出测试_%02d.sql", i), text: "SELECT 1", view: defaultView()}
		d.app.nextID++
		d.app.sessions = append(d.app.sessions, s)
	}
	d.app.active = len(d.app.sessions) - 1
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1100), Bottom: d.px(720)})
	return d
}

func TestSQLTabOverflowRightmostActiveTabStaysVisibleAcrossRepaints(t *testing.T) {
	d := newSQLTabOverflowFixture(t)
	surface := testOffscreenSurface(t, d.px(1100))
	defer surface.release()
	paint := func() {
		d.hits.reset()
		d.paintSessionBar(surface.dc, d.layout)
	}
	d.activateSession(d.app.active)
	for frame := 0; frame < 5; frame++ {
		paint()
		active := d.app.active
		var tabHit, closeHit *hitRegion
		for i := range d.hits.regions {
			h := &d.hits.regions[i]
			if int(h.action.n) != active {
				continue
			}
			if h.action.kind == "tab" {
				tabHit = h
			}
			if h.action.kind == "tab-close" {
				closeHit = h
			}
		}
		if tabHit == nil || closeHit == nil {
			t.Fatalf("frame %d: missing active tab/close hit: tab=%v close=%v", frame, tabHit != nil, closeHit != nil)
		}
		viewLeft := d.layout.sessionBar.Left + d.px(PaneContentPad)
		viewRight := viewLeft + d.tabViewportW
		if tabHit.rect.Left < viewLeft || tabHit.rect.Right > viewRight {
			t.Fatalf("frame %d: active tab outside view: hit=%+v view=[%d,%d] scroll=%d", frame, tabHit.rect, viewLeft, viewRight, d.tabScroll)
		}
		if tabHit.rect.Right-tabHit.rect.Left != d.tabWidths[active] {
			t.Fatalf("frame %d: active tab clipped: width=%d want=%d", frame, tabHit.rect.Right-tabHit.rect.Left, d.tabWidths[active])
		}
		if closeHit.rect.Right-closeHit.rect.Left < d.px(16) {
			t.Fatalf("frame %d: close hit clipped to %d", frame, closeHit.rect.Right-closeHit.rect.Left)
		}
		if frame > 0 && d.tabRevealPending {
			t.Fatalf("frame %d: tabRevealPending should be false after reveal", frame)
		}
	}
	// Manual scrolling must still stick at zero (V10 contract).
	d.tabScroll = 0
	paint()
	if d.tabScroll != 0 {
		t.Fatalf("manual tab scroll was pulled back: %d", d.tabScroll)
	}
}

func TestSQLHistoryTabDistinctTitleAndTabsPopupSublabel(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSQL
	s.queryDatabase = "IcsHis6"
	s.explorer.hist = []explorerHistoryEntry{
		{sql: "SELECT * FROM orders", database: "IcsHis6"},
		{sql: "UPDATE customers SET active = 1", database: "IcsHis6"},
		{sql: "SELECT * FROM orders", database: "IcsHis6"},
	}
	before := len(d.app.sessions)
	d.v4OpenHistory(s, 0)
	d.v4OpenHistory(s, 1)
	d.v4OpenHistory(s, 2)
	got := d.app.sessions[before:]
	if len(got) != 3 {
		t.Fatalf("history opened %d tabs want 3", len(got))
	}
	if got[0].name == "历史 SQL.sql" || got[1].name == "历史 SQL.sql" || got[0].name == got[1].name {
		t.Fatalf("history tab names not distinct: %q %q", got[0].name, got[1].name)
	}
	if got[2].name != "orders 查询 (2).sql" {
		t.Fatalf("duplicate history tab title = %q", got[2].name)
	}
	d.openToolbarPopup("tabs", wapi.RECT{Left: d.px(20), Top: d.px(20), Right: d.px(120), Bottom: d.px(46)})
	if !d.toolPopup.open || len(d.toolPopup.items) != len(d.app.sessions) {
		t.Fatalf("tabs popup missing: open=%v items=%d", d.toolPopup.open, len(d.toolPopup.items))
	}
	for i, it := range d.toolPopup.items {
		if it.sub == "SQL 标签" {
			t.Fatalf("tab %d still has hardcoded sublabel", i)
		}
		if i >= before && !strings.Contains(it.sub, " · SELECT") && !strings.Contains(it.sub, " · UPDATE") {
			t.Fatalf("tab %d sublabel lacks SQL summary: %q", i, it.sub)
		}
	}
}
