package main

import (
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuditDetailChainDragFocus(t *testing.T) {
	d := followupWindow()
	r := box(0, 52, 1280, 750)
	d.layout.workArea = r
	for i := range d.app.history {
		h := &d.app.history[i]
		h.id = h.target
		h.corrID = "attempts"
		h.startedAt = time.Unix(int64(2-i), 0)
	}
	paintFollowupAudit(d, r)
	d.auditRowOpenByIndex(0)
	paintFollowupAudit(d, r)
	a := &d.app.audit
	if a.detailRect.Top != r.Bottom-d.px(216) {
		t.Fatal(a.detailRect)
	}
	for y, want := range map[int32]int32{r.Top: 450, r.Bottom: 150} {
		d.resizeAuditDetail(y)
		paintFollowupAudit(d, r)
		if r.Bottom-a.detailRect.Top != want {
			t.Fatal(a.detailRect)
		}
	}
	for _, tab := range []int{1, 0, 2} {
		d.dispatch(act("audit-tab", "", tab))
		paintFollowupAudit(d, r)
		if a.detailTab != tab {
			t.Fatal(tab)
		}
	}
	if len(a.chainRows) != 2 || a.chainRows[0] != d.app.history[1] || auditFocusIndex(d, "audit-chain", 0) < 0 {
		t.Fatal("chain order")
	}
	d.dispatch(act("audit-chain", "", 0))
	paintFollowupAudit(d, r)
	if a.detail != d.app.history[1] || a.detailTab != 0 || !d.onKeyDown(vkEscape) {
		t.Fatal("chain jump")
	}
	paintFollowupAudit(d, r)
	if a.detailOpen || d.focusIndex != auditFocusIndex(d, "histrow", 1) {
		t.Fatal("focus")
	}
	d.app.history = auditLayoutHistory()
	paintFollowupAudit(d, r)
	a.page = 1
	a.statusFilter = "success"
	paintFollowupAudit(d, r)
	if a.page != 0 {
		t.Fatal("status page")
	}
	d.dispatch(act("audit-reset", "", 0))
	d.dispatch(act("audit-sort", "duration", 0))
	paintFollowupAudit(d, r)
	if a.paintedRows[0].elapsed < a.paintedRows[1].elapsed {
		t.Fatal("sort")
	}
}
func TestAuditEditLifecycle(t *testing.T) {
	d, _, _ := sidebarFilterFixture(t)
	d.switchModule(moduleAudit)
	d.layout.workArea = v5WorkArea(1280, 800)
	paintFollowupAudit(d, d.layout.workArea)
	check := func(want bool) {
		t.Helper()
		for _, kind := range []string{auditTargetEdit, auditSearchEdit} {
			h := d.sidebarFilterEdit(kind)
			if h == 0 || wapi.IsWindowVisible(h) != want {
				t.Fatalf("%s visible expected %t", kind, want)
			}
		}
	}
	check(true)
	for _, kind := range []string{auditTargetEdit, auditSearchEdit} {
		h := d.sidebarFilterEdit(kind)
		wapi.SendMessageW(h, 0x0102, 'z', 0)
		wapi.SendMessageW(h, 0x0102, '\t', 0)
		if d.sidebarFilterKeyword(kind) != "z" {
			t.Fatal(kind)
		}
	}
	d.switchModule(moduleSQL)
	check(false)
	d.switchModule(moduleAudit)
	d.layout.workArea = v5WorkArea(1280, 800)
	paintFollowupAudit(d, d.layout.workArea)
	check(true)
	d.modal.open = true
	d.syncSidebarFilterEdits()
	check(false)
	d.modal.open = false
	d.syncSidebarFilterEdits()
	check(true)
}
func waitAuditJob(t *testing.T, d *nativeWindow) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for d.app.audit.exporting || d.app.audit.refreshing {
		if time.Now().After(until) {
			t.Fatal("audit job timeout")
		}
		time.Sleep(time.Millisecond)
		d.drainPending()
	}
}
func TestAuditExportFilteredEvidence(t *testing.T) {
	d := apiUXWindow(t)
	d.hwnd = newFilterHostWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAudit
	dir := t.TempDir()
	store, err := audit.Open(filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i, id := range []string{"keep", "omit"} {
		r := audit.Record{ID: id, Module: audit.ModuleSQL, Action: "run-query", State: "failed", RefID: id, AssetID: "private-asset", SessionID: "private-session", SQLPreview: "private-preview", Target: "database", Environment: core.EnvProduction, StartedAt: time.Now(), Duration: time.Second}
		if i == 1 {
			r.State = "succeeded"
		}
		if err := store.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	d.live = &liveWorkbench{history: store}
	d.refreshAudit(true)
	waitAuditJob(t, d)
	if len(d.app.history) != 2 {
		t.Fatal("missing refresh")
	}
	a := &d.app.audit
	a.search = "private-preview"
	a.targetFilter = "BASE"
	a.statusFilter = "failed"
	a.view = "production"
	a.minDuration = time.Second
	a.period = "today"
	a.moduleFilter = "SQL"
	check := func(data string) {
		t.Helper()
		if !strings.Contains(data, "keep") || strings.Contains(data, "omit") || strings.Contains(data, "private-") {
			t.Fatalf("bad evidence %q", data)
		}
	}
	check(audit.EvidenceJSON(auditEvidenceRecord(d.auditRows()[0])))
	check(audit.EvidenceJSON(auditEvidenceRecord(historyEntry{id: "keep", detail: "private-legacy"})))
	for _, mode := range []string{"live", "mock"} {
		if mode == "mock" {
			d.live = nil
		}
		for _, format := range []audit.ExportFormat{audit.ExportCSV, audit.ExportJSONL} {
			dest := filepath.Join(dir, mode+"."+string(format))
			d.downloadDialogTarget = func(string, string) string { return dest }
			d.startAuditExport(format)
			waitAuditJob(t, d)
			data, err := os.ReadFile(dest)
			if err != nil {
				t.Fatal(err)
			}
			check(string(data))
			if err = os.WriteFile(dest, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			d.startAuditExport(format)
			waitAuditJob(t, d)
			old, _ := os.ReadFile(dest)
			if string(old) != "old" || !d.confirm.open || d.confirm.kind != confirmDefaultCancel {
				t.Fatalf("overwrite guard %s %s", mode, format)
			}
			a.search = "no-match"
			d.confirmAccepted()
			waitAuditJob(t, d)
			a.search = "private-preview"
			data, _ = os.ReadFile(dest)
			check(string(data))
		}
	}

}

func TestAuditContextAndOptions(t *testing.T) {
	d := followupWindow()
	d.app.history = auditLayoutHistory()
	d.app.history[1].corrID = ""
	r := box(0, 52, 1280, 750)
	paintFollowupAudit(d, r)
	for i := 0; i < 2; i++ {
		hit, ok := d.hits.focusRect(auditFocusIndex(d, "histrow", i))
		if !ok || !d.auditContext(hit.rect.Left+10, hit.rect.Top+10) {
			t.Fatal("context missing")
		}
		m := d.explorerMenu
		if len(m.items) != 5 || m.items[4].disabled != (i == 1) {
			t.Fatal("correlation action availability")
		}
		if i == 0 {
			m.onChoose("corr")
			if len(d.auditRows()) != 2 {
				t.Fatal("chain filter")
			}
		} else {
			m.onChoose("filter")
			if d.app.audit.targetFilter != d.app.history[i].target {
				t.Fatal("target filter")
			}
		}
		d.dispatch(act("audit-reset", "", 0))
	}
	d.auditChoose("audit-period", "7d")
	d.auditChoose("audit-duration", "500")
	if !d.auditOptions("audit-period")[3].checked || !d.auditOptions("audit-duration")[2].checked {
		t.Fatal("drop-down selection")
	}
	d.dispatch(act("audit-reset", "", 0))
	if len(d.auditRows()) != 36 {
		t.Fatal("reset")
	}
}
