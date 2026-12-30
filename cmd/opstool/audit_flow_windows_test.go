package main

import (
	"fmt"
	"github.com/twgh/xcgui/wapi"
	"math"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAuditDetailChainDragFocus(t *testing.T) {
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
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
	defer p17ReleaseWindowGDI(d, d.painter)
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

// auditSideHits 返回审计侧栏筛选行的命中（绘制顺序）；顶栏与行内的同类型动作不计入。
func auditSideHits(d *nativeWindow) []hitRegion {
	side := d.app.audit.sideRect
	var rows []hitRegion
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "audit-view", "audit-module", "audit-status":
			if h.rect.Left >= side.Left && h.rect.Right <= side.Right && h.rect.Top >= side.Top && h.rect.Bottom <= side.Bottom {
				rows = append(rows, h)
			}
		}
	}
	return rows
}

// TestAuditSideSelectionAndExportPopup：「全部记录」仅在未叠加筛选时独占高亮，
// 模块与状态行只按自身字段点亮；无格式参数的导出入口按锚点弹出格式菜单。
func TestAuditSideSelectionAndExportPopup(t *testing.T) {
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.audit
	lit := func(want ...string) {
		t.Helper()
		paintFollowupAudit(d, box(0, 52, 1280, 750))
		rows := auditSideHits(d)
		got := make([]string, 0, len(rows))
		for _, h := range rows {
			if auditSideSelected(a, h.action.kind[len("audit-"):], h.action.a) {
				got = append(got, h.label)
			}
		}
		if len(rows) != 9 || !slices.Equal(got, want) {
			t.Fatalf("rows=%d lit=%v want %v", len(rows), got, want)
		}
	}
	lit("全部记录")
	d.dispatch(act("audit-module", "SQL", 0))
	lit("SQL 查询")
	d.dispatch(act("audit-status", "failed", 0))
	lit("SQL 查询", "失败")
	a.corrFilter = "run-link"
	lit("SQL 查询", "失败")
	d.dispatch(act("audit-reset", "", 0))
	lit("全部记录")
	d.dispatch(act("audit-status", "failed", 0))
	lit("失败")
	d.dispatch(act("audit-view", "all", 0))
	lit("全部记录")

	// 侧栏底部导出：命中矩形即锚点 3，点击弹出 CSV / JSONL。
	hit, ok := d.hits.focusRect(auditFocusIndex(d, "audit-export", 3))
	if !ok || hit.rect != a.anchors[3] || hit.rect.Left < a.sideRect.Left || hit.rect.Bottom > a.sideRect.Bottom {
		t.Fatalf("side export anchor %+v hit=%+v ok=%t side=%+v", a.anchors[3], hit.rect, ok, a.sideRect)
	}
	d.dispatch(act("audit-export", "", 3))
	items := d.toolPopup.items
	if !d.toolPopup.open || d.toolPopup.kind != "audit-export" || len(items) != 2 || items[0].title != "导出 CSV" || items[0].value != "csv" || items[1].title != "导出 JSONL" || items[1].value != "jsonl" {
		t.Fatalf("export menu open=%t kind=%q items=%+v", d.toolPopup.open, d.toolPopup.kind, items)
	}

	// 窄窗顶栏「导出」绑定锚点 2；未带或越界的序号回退到锚点 2。
	paintFollowupAudit(d, box(0, 52, 520, 750))
	if hit, ok = d.hits.focusRect(auditFocusIndex(d, "audit-export", 2)); !ok || hit.rect.Right <= hit.rect.Left || hit.rect != a.anchors[2] {
		t.Fatalf("narrow export anchor %+v hit=%+v ok=%t", a.anchors[2], hit.rect, ok)
	}
	for _, n := range []int{2, 0, 9} {
		d.dispatch(act("audit-export", "", n))
		if !d.toolPopup.open || d.toolPopup.kind != "audit-export" || len(d.toolPopup.items) != 2 {
			t.Fatalf("narrow export menu n=%d open=%t", n, d.toolPopup.open)
		}
	}
}

// TestAuditSideHighlightPixels：离屏渲染复核亮暗主题下的侧栏单高亮。
func TestAuditSideHighlightPixels(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			d := uiGateWindow(96, dark)
			defer p17ReleaseWindowGDI(d, d.painter)
			d.app.module = moduleAudit
			d.app.history = auditLayoutHistory()
			client := box(0, 0, d.px(1280), d.px(800))
			buf, pixels, ok := newIconBitmap(0, client.Right)
			if !ok {
				t.Fatal("allocate audit side DIB")
			}
			defer buf.release()
			lit := func(want ...string) {
				t.Helper()
				d.paintFrame(buf.dc, client, false)
				flushIconGDI.Call()
				var got []string
				for _, h := range auditSideHits(d) {
					x, y := h.rect.Left+d.px(8), (h.rect.Top+h.rect.Bottom)/2
					if pixels[y*client.Right+x] == d.painter.col().Selected {
						got = append(got, h.label)
					}
				}
				if !slices.Equal(got, want) {
					t.Fatalf("lit=%v want %v", got, want)
				}
			}
			lit("全部记录")
			d.dispatch(act("audit-status", "failed", 0))
			lit("失败")
			d.dispatch(act("audit-module", "SQL", 0))
			lit("SQL 查询", "失败")
			d.dispatch(act("audit-view", "all", 0))
			lit("全部记录")
		})
	}
}

func auditHistoryIDs(rows []historyEntry) []string {
	ids := make([]string, len(rows))
	for i, h := range rows {
		ids[i] = h.id
	}
	return ids
}

// TestAuditRefreshMergeKeepsNewEvents：刷新读盘期间新到达的事件不丢失（含列表
// 长度不变的裁剪场景）；磁盘轮转淘汰的旧记录不复活；真实刷新路径同口径。
func TestAuditRefreshMergeKeepsNewEvents(t *testing.T) {
	entries := func(ids ...string) []historyEntry {
		rows := make([]historyEntry, len(ids))
		for i, id := range ids {
			rows[i] = historyEntry{id: id, title: id}
		}
		return rows
	}
	prev := map[string]struct{}{}
	for _, id := range []string{"a", "b", "c", "d"} {
		prev[id] = struct{}{}
	}
	for _, c := range []struct {
		name                     string
		current, refreshed, want []string
	}{
		{"长度不变仍保留新事件", []string{"n", "d", "c", "b"}, []string{"d", "c", "b"}, []string{"n", "d", "c", "b"}},
		{"无裁剪", []string{"n", "d", "c", "b", "a"}, []string{"d", "c", "b", "a"}, []string{"n", "d", "c", "b", "a"}},
		{"已入快照的新事件不重复", []string{"n", "d", "c", "b", "a"}, []string{"n", "d", "c", "b", "a"}, []string{"n", "d", "c", "b", "a"}},
		{"轮转淘汰的旧记录不复活", []string{"d", "c", "b", "a"}, []string{"d", "c"}, []string{"d", "c"}},
		{"无 ID 条目不保留", []string{"", "n", "d"}, []string{"d"}, []string{"n", "d"}},
	} {
		if got := auditHistoryIDs(mergeRefreshedAuditHistory(entries(c.current...), entries(c.refreshed...), prev)); !slices.Equal(got, c.want) {
			t.Fatalf("%s: got %v want %v", c.name, got, c.want)
		}
	}

	// 真实刷新路径：快照读完、UI 回调执行前到达的事件，在列表长度不变时仍被保留。
	store, err := audit.Open(filepath.Join(t.TempDir(), "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	d := apiUXWindow(t)
	d.app.module = moduleAudit
	d.live = &liveWorkbench{history: store}
	// s0 最早、s3 最新：内存列表与刷新结果同为最新在前。
	for i := 0; i < 4; i++ {
		rec := audit.Record{ID: fmt.Sprintf("s%d", i), Module: audit.ModuleSQL, Action: "run-query", RefID: fmt.Sprintf("run-%d", i), State: "succeeded", StartedAt: now.Add(-time.Duration(4-i) * time.Minute), Duration: time.Second}
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
		d.app.history = append([]historyEntry{auditHistoryEntry(rec)}, d.app.history...)
	}
	d.refreshAudit(false)
	deadline := time.Now().Add(8 * time.Second)
	for {
		d.eventMu.Lock()
		queued := len(d.pending)
		d.eventMu.Unlock()
		if queued > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("refresh callback missing")
		}
		time.Sleep(time.Millisecond)
	}
	fresh := audit.Record{ID: "fresh", Module: audit.ModuleAPI, Action: "http-request", RefID: "req-fresh", State: "succeeded", StartedAt: now, Duration: time.Second}
	if err := store.Append(fresh); err != nil {
		t.Fatal(err)
	}
	d.app.history = append([]historyEntry{auditHistoryEntry(fresh)}, d.app.history[:len(d.app.history)-1]...)
	d.drainPending()
	if got := auditHistoryIDs(d.app.history); !slices.Equal(got, []string{"fresh", "s3", "s2", "s1", "s0"}) {
		t.Fatalf("history after refresh %v", got)
	}
}

// TestAuditExportFilterTimeFrom：导出过滤透传时间下限；缺少开始时间的记录按
// 完成时间归属，与 UI 筛选同口径。
func TestAuditExportFilterTimeFrom(t *testing.T) {
	store, err := audit.Open(filepath.Join(t.TempDir(), "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	old := now.AddDate(0, 0, -3)
	for _, rec := range []audit.Record{
		{ID: "finished-now", Module: audit.ModuleSQL, Action: "run-query", RefID: "r1", State: "succeeded", FinishedAt: now},
		{ID: "finished-old", Module: audit.ModuleSQL, Action: "run-query", RefID: "r2", State: "succeeded", FinishedAt: old},
		{ID: "started-now", Module: audit.ModuleSQL, Action: "run-query", RefID: "r3", State: "succeeded", StartedAt: now},
		{ID: "started-old", Module: audit.ModuleSQL, Action: "run-query", RefID: "r4", State: "succeeded", StartedAt: old},
	} {
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	d := followupWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.audit
	a.period = "today"
	crit := a.criteria(now)
	filter := crit.exportFilter()
	if !filter.TimeFrom.Equal(crit.from) {
		t.Fatalf("export time bound %v ≠ criteria %v", filter.TimeFrom, crit.from)
	}
	page, total, err := store.Query(filter, audit.QueryPage{Limit: math.MaxInt})
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(page))
	for i, r := range page {
		got[i] = r.ID
	}
	slices.Sort(got)
	if total != 2 || !slices.Equal(got, []string{"finished-now", "started-now"}) {
		t.Fatalf("time-bounded export total=%d rows=%v", total, got)
	}
	a.period = ""
	if !a.criteria(now).exportFilter().TimeFrom.IsZero() {
		t.Fatal("export without period must not bound time")
	}
}
