package main

import (
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func followupWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAudit
	d.app.history = []historyEntry{
		{time: "14:59:42", title: "打开查询", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 48 * time.Millisecond, rows: 126},
		{time: "14:42:09", title: "发送请求", target: "gateway.example", module: "API", status: statusFailed, elapsed: 88 * time.Millisecond},
	}
	return d
}

func paintFollowupAudit(d *nativeWindow, area wapi.RECT) {
	d.hits.reset()
	d.paintAudit(0, area)
}

func auditFocusIndex(d *nativeWindow, kind string, index int) int {
	for i := 0; i < d.hits.focusCount(); i++ {
		h, _ := d.hits.focusRect(i)
		if h.action.kind == kind && (index < 0 || h.action.n == index) {
			return i
		}
	}
	return -1
}

func TestFollowupAuditClickUsesPaintedRecord(t *testing.T) {
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.audit.moduleFilter = "API"
	area := box(0, 52, 1440, 820)
	selected := d.app.history[1]
	paintFollowupAudit(d, area)
	index := auditFocusIndex(d, "histrow", 0)
	row, ok := d.hits.focusRect(index)
	if !ok {
		t.Fatal("filtered audit row not focusable")
	}
	// A new matching event arrived after drawing but before clicking.
	d.app.history = append([]historyEntry{{title: "新事件", module: "API"}}, d.app.history...)
	d.onMouseUp(uintptr(uint16((row.rect.Left+row.rect.Right)/2)) | uintptr(uint16((row.rect.Top+row.rect.Bottom)/2))<<16)
	paintFollowupAudit(d, area)
	if !d.app.audit.detailOpen || d.app.audit.detail != selected {
		t.Fatal("clicked row did not open the record drawn in that frame")
	}
	if d.focusIndex != auditFocusIndex(d, "audit-detail-close", -1) {
		t.Fatal("open did not focus close")
	}
	if !d.onKeyDown(vkEscape) {
		t.Fatal("Escape did not close")
	}
	paintFollowupAudit(d, area)
	if d.app.audit.detailOpen || d.focusIndex != auditFocusIndex(d, "histrow", 1) {
		t.Fatal("close did not restore the original row after insertion")
	}
}

func TestFollowupAuditFilterDoesNotSwitchRecords(t *testing.T) {
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	area := box(0, 52, 1000, 650)
	selected := d.app.history[0]
	d.auditRowOpen(selected)
	d.app.audit.search = "查询"
	paintFollowupAudit(d, area)
	if !d.app.audit.detailOpen || d.app.audit.detail != selected {
		t.Fatal("matching filter changed audit selection")
	}
	d.app.audit.moduleFilter = "API"
	paintFollowupAudit(d, area)
	if d.app.audit.detailOpen || d.focusIndex != auditFocusIndex(d, "audit-search", -1) {
		t.Fatal("excluding selected record should close and focus search")
	}
	d.app.history = nil
	paintFollowupAudit(d, area)
	if auditFocusIndex(d, "histrow", -1) >= 0 {
		t.Fatal("empty audit table registered a record")
	}
}

func TestFollowupAuditDistinctSameNameRecords(t *testing.T) {
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	first := d.app.history[0]
	second := first
	second.target = "other-db"
	d.app.history = []historyEntry{first, second}
	d.auditRowOpen(second)
	area := box(0, 52, 1000, 650)
	paintFollowupAudit(d, area)
	if d.app.audit.detail != second {
		t.Fatal("same-name records mismatched")
	}
	d.app.history = []historyEntry{first}
	paintFollowupAudit(d, area)
	if d.app.audit.detailOpen {
		t.Fatal("same-name record retained the other record's detail")
	}
}

func TestFollowupAuditCompactKeyboardOpenAndClose(t *testing.T) {
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	if d.onKeyDown(vkF5Key) {
		t.Fatal("audit must not dispatch SQL run shortcuts")
	}
	d.app.theme = newTheme(true)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history[1].target = strings.Repeat("very.long.target.", 12)
	for _, width := range []int32{800, 640} {
		area := box(0, 52, width, 520)
		paintFollowupAudit(d, area)
		d.focusIndex = auditFocusIndex(d, "histrow", 1)
		if d.focusIndex < 0 || !d.onKeyDown(vkReturn) || !d.app.audit.detailOpen {
			t.Fatalf("width %d: Enter did not open detail", width)
		}
		paintFollowupAudit(d, area)
		close, ok := d.hits.focusRect(d.focusIndex)
		if !ok || close.action.kind != "audit-detail-close" ||
			close.rect.Left < area.Left || close.rect.Right > area.Right {
			t.Fatalf("width %d: close focus missing or outside panel", width)
		}
		if auditFocusIndex(d, "histrow", 1) < 0 || close.rect.Top < d.app.audit.detailRect.Top || !d.onKeyDown(vkReturn) {
			t.Fatalf("width %d: list or close handling incorrect", width)
		}
		paintFollowupAudit(d, area)
		if d.app.audit.detailOpen || d.focusIndex != auditFocusIndex(d, "histrow", 1) {
			t.Fatalf("width %d: keyboard close did not restore row", width)
		}
	}
}

func TestFollowupSQLHistoryUsesSeparateAction(t *testing.T) {
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSQL
	d.app.currentSession().view.resultTab = resultTabHistory
	d.paintResultHistory(0, box(0, 0, 760, 400))
	if auditFocusIndex(d, "histrow", -1) >= 0 || auditFocusIndex(d, "sql-histrow", 0) < 0 {
		t.Fatal("SQL history must have its own focus action")
	}
	d.dispatch(act("histrow", "", 0))
	if d.app.audit.detailOpen || d.sqlHistory.detailOpen {
		t.Fatal("audit action unexpectedly opened SQL history")
	}
	d.dispatch(act("sql-histrow", "", 0))
	if d.app.audit.detailOpen || !d.sqlHistory.detailOpen {
		t.Fatal("SQL history was routed to audit")
	}
}
