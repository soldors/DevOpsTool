package main

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/editor"
)

func TestCloseSSHAllSessionsDisconnectsClearsInventoryAndSignalsReclaim(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.reclaim.enabled = true
	defer d.reclaim.stop()

	d.app.inventory.sshOK = map[string]sshHost{
		"ssh:h1": {id: "h1", host: "10.0.0.1"},
		"ssh:h2": {id: "h2", host: "10.0.0.2"},
	}
	d.app.inventory.tests = map[string]assetProbe{
		"ssh:h1": {},
		"ssh:h2": {},
	}
	s1 := &sshSession{id: 1, hostID: "h1", status: sshConnected,
		scrollback: []termHistoryLine{{text: "line1"}}, mainGrid: &termGrid{}, altGrid: &termGrid{}}
	s2 := &sshSession{id: 2, hostID: "h2", status: sshConnected,
		scrollback: []termHistoryLine{{text: "line2"}}, mainGrid: &termGrid{}, altGrid: &termGrid{}}
	d.app.ssh.sessions = []*sshSession{s1, s2}
	d.app.ssh.active = 1

	d.closeSSHAllSessions()

	for _, sess := range []*sshSession{s1, s2} {
		if !sess.userDisconnected {
			t.Fatalf("session %d not marked userDisconnected", sess.id)
		}
		if len(sess.scrollback) != 0 || sess.mainGrid != nil || sess.altGrid != nil {
			t.Fatalf("session %d retained scrollback/grid references", sess.id)
		}
	}
	if len(d.app.inventory.sshOK) != 0 || len(d.app.inventory.tests) != 0 {
		t.Fatalf("inventory not cleared: sshOK=%v tests=%v", d.app.inventory.sshOK, d.app.inventory.tests)
	}
	if len(d.app.ssh.sessions) != 0 || d.app.ssh.active != -1 {
		t.Fatalf("SSH sessions not cleared: n=%d active=%d", len(d.app.ssh.sessions), d.app.ssh.active)
	}
	if !d.reclaim.checkLast || d.reclaim.timer == nil {
		t.Fatalf("closeSSHAllSessions did not schedule reclaim: checkLast=%v timer=%v", d.reclaim.checkLast, d.reclaim.timer != nil)
	}
}

func TestCloseSQLTabsForAssetReleasesPanesAndSignalsReclaim(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	d := &nativeWindow{
		hwnd: parent, dpi: 96, app: newWorkbenchState(), editorLib: lib,
		panes: map[int]*editor.Pane{}, explorerV4: true,
	}
	d.painter = newNativePainter(96, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	defer d.releaseAllPanes()
	d.app.module = moduleSQL
	d.app.sessions = []*session{
		{id: 11, name: "orders-a", assetID: "a1", text: "SELECT 1", view: defaultView()},
		{id: 12, name: "orders-b", assetID: "a1", text: "SELECT 2", view: defaultView()},
	}
	for _, s := range d.app.sessions {
		s.result = liveSnapshot(&core.ResultSnapshot{
			Columns: make([]core.Column, 4),
			Rows:    make([]core.Row, 128),
		})
		if err := d.ensurePane(s); err != nil {
			t.Fatalf("create real Scintilla pane for %d: %v", s.id, err)
		}
	}
	d.app.active = 1
	d.reclaim.enabled = true
	defer d.reclaim.stop()

	if d.sqlPane == nil || d.sqlPane.Hwnd() == 0 || !wapi.IsWindow(d.sqlPane.Hwnd()) {
		t.Fatal("missing shared real Scintilla pane")
	}
	handle := d.sqlPane.Hwnd()
	if len(d.panes) != 1 {
		t.Fatalf("panes map must only hold the active session: %d", len(d.panes))
	}
	if len(d.slimBySci) != 1 {
		t.Fatalf("expected exactly one slim scrollbar set, got %d", len(d.slimBySci))
	}

	d.closeSQLTabsForAsset("a1")

	if len(d.app.sessions) != 0 || len(d.panes) != 0 || d.sqlPane != nil {
		t.Fatalf("sessions/panes retained: sessions=%d panes=%d sqlPane=%v", len(d.app.sessions), len(d.panes), d.sqlPane)
	}
	if wapi.IsWindow(handle) {
		t.Fatalf("Scintilla pane window %#x leaked after asset deletion", handle)
	}
	if len(d.slimBySci) != 0 {
		t.Fatalf("slim scrollbars retained after last SQL tab closed: %d", len(d.slimBySci))
	}
	if d.emptyExplorer == nil {
		t.Fatal("empty explorer state not retained when all SQL tabs removed")
	}
	if !d.reclaim.checkLast || d.reclaim.timer == nil || d.reclaim.dropped == 0 {
		t.Fatalf("reclaim signal missing: checkLast=%v timer=%v dropped=%d", d.reclaim.checkLast, d.reclaim.timer != nil, d.reclaim.dropped)
	}
}

func TestAPICloseLastTabSignalsLastReclaimAndHistoryDraftDedup(t *testing.T) {
	d := apiUXWindow(t)
	d.reclaim.enabled = true
	defer d.reclaim.stop()
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "coll", reqs: []apiRequestSpec{{id: "r1", name: "req", method: "GET", url: "http://127.0.0.1/a"}}}}
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}}
	a.activeTabIndex = 0
	a.response = &apiResponse{body: "small"}
	a.respRawBody = "small"
	d.apiCloseTabAt(0)
	if len(a.openTabs) != 0 {
		t.Fatalf("API tabs left=%d", len(a.openTabs))
	}
	if !d.reclaim.checkLast || d.reclaim.timer == nil {
		t.Fatalf("closing last API tab did not signal last reclaim: checkLast=%v timer=%v", d.reclaim.checkLast, d.reclaim.timer != nil)
	}

	// Opening the same deleted-request history twice reuses one clean draft tab.
	h := apiHistoryWindow(t)
	ha := &h.app.api
	if ha.pending {
		t.Fatal("unexpected pending state")
	}
	h.app.audit.rowsCache = nil
	h.openAPIHistoryDraft(0)
	h.openAPIHistoryDraft(0)
	if len(ha.openTabs) != 1 {
		t.Fatalf("duplicate history drafts: tabs=%d", len(ha.openTabs))
	}
	if ha.activeTabIndex != 0 || ha.openTabs[0].historyEntryID != ha.historyEntries()[0].id {
		t.Fatalf("history draft not active/deduped by history id: active=%d tab=%+v", ha.activeTabIndex, ha.openTabs[0])
	}
}

func TestPrependAuditHistoryRespectsMemoryCap(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = nil
	total := auditMemoryLimit + 50
	for i := 0; i < total; i++ {
		d.prependAuditHistory(historyEntry{id: fmt.Sprintf("e%d", i), title: fmt.Sprintf("entry-%d", i)})
	}
	if len(d.app.history) != auditMemoryLimit {
		t.Fatalf("history len=%d want %d", len(d.app.history), auditMemoryLimit)
	}
	if d.app.history[0].id != fmt.Sprintf("e%d", total-1) {
		t.Fatalf("newest entry not at index 0: got %q", d.app.history[0].id)
	}
	if tail := d.app.history[auditMemoryLimit-1].id; tail != fmt.Sprintf("e%d", total-auditMemoryLimit) {
		t.Fatalf("oldest retained entry=%q", tail)
	}
}
