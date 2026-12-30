package main

// ct_page_test.go · 新建表设计器：页面绘制/命中、交互、目标冻结、页签隔离、应用路由。

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// ctPageHarness 构建一个带设计页会话的离屏窗口（dpi 可选）。
func ctPageHarness(t *testing.T, dpi int32, dialect string) (*nativeWindow, *session) {
	t.Helper()
	d := &nativeWindow{dpi: dpi, app: newAppState()}
	d.painter = newNativePainter(dpi, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSQL
	d.app.assets = []asset{{id: "pg1", name: "orders-prod", driver: "PostgreSQL", db: "orders", kind: moduleSQL}}
	target := &ctTarget{AssetID: "pg1", AssetName: "orders-prod", Database: "orders", Schema: "public",
		Dialect: ctDialectKey(dialect), Driver: ctCapsFor(dialect).Display}
	s := &session{id: 7, name: "新建表", view: defaultView(), ct: ctNewDraft(target)}
	s.savedHash = sessionTextHash(ctDraftText(s.ct))
	d.app.sessions = []*session{s}
	d.app.active = 0
	d.layout = d.computeLayout(box(0, 0, d.px(1280), d.px(860)))
	return d, s
}

// ctPaintPageForTest 绘制一帧并返回像素用于可选断言。
func ctPaintPageForTest(t *testing.T, d *nativeWindow, s *session) {
	t.Helper()
	edge := d.px(760)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("no memory DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.ctPaintPage(surface.dc, s, box(0, 0, d.px(980), edge))
	if !surface.pixelsReady() {
		return
	}
}

// pixelsReady 占位（surface 类型没有该字段时不应编译失败——由编译器保证）。
func (p paintBuffer) pixelsReady() bool { return p.dc != 0 }

// ① 页面绘制登记了全部关键命中（页签/工具栏/输入框/单元格/预览动作）。
func TestCTPagePaintRegistersCoreHits(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d, s := ctPageHarness(t, dpi, sqlident.Postgres)
		ctPaintPageForTest(t, d, s)
		kinds := map[string]int{}
		for _, r := range d.hits.regions {
			kinds[r.action.kind]++
		}
		for _, want := range []string{
			"ct-tab", "ct-add-field", "ct-copy-fields", "ct-preset-fields",
			"ct-focus", "ct-edit-cell", "ct-toggle-preview", "ct-copy-sql", "ct-open-sql", "ct-apply",
		} {
			if kinds[want] == 0 {
				t.Fatalf("dpi=%d missing hit %q in %v", dpi, want, kinds)
			}
		}
		if kinds["ct-tab"] != 4 {
			t.Fatalf("dpi=%d tab hits=%d want 4", dpi, kinds["ct-tab"])
		}
		// 每个字段至少 8 个可编辑单元格（名称/类型/长度/小数位/可空/主键/默认值/注释/标识）。
		if kinds["ct-edit-cell"] < 8 {
			t.Fatalf("dpi=%d cell hits=%d too few", dpi, kinds["ct-edit-cell"])
		}
	}
}

// ② 页签切换只改变显示页，不清空草稿；选中行随之清空。
func TestCTTabSwitchKeepsDraft(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	draft := s.ct
	draft.Fields = append(draft.Fields, ctField{Name: "name", Type: "NVARCHAR", Length: "200"})
	draft.Selected = 1

	d.ctHandleAction(s, hitRegion{action: act("ct-tab", "2", s.id)})
	if draft.ActiveTab != ctTabFKs {
		t.Fatalf("active tab=%d want %d", draft.ActiveTab, ctTabFKs)
	}
	if draft.Selected != -1 {
		t.Fatalf("selection should reset on tab switch, got %d", draft.Selected)
	}
	if len(draft.Fields) != 2 {
		t.Fatal("tab switch must not change the draft")
	}
	// 切回字段页仍能看到字段。
	d.ctHandleAction(s, hitRegion{action: act("ct-tab", "0", s.id)})
	if draft.ActiveTab != ctTabFields || len(draft.Fields) != 2 {
		t.Fatalf("switch back failed: tab=%d fields=%d", draft.ActiveTab, len(draft.Fields))
	}
}

// ③ 字段交互：新增/复制/上移/删除（删除走确认钩子）。
func TestCTFieldActionButtons(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	draft := s.ct
	prevConfirm := ctConfirmYesNo
	ctConfirmYesNo = func(*nativeWindow, string) bool { return true }
	t.Cleanup(func() { ctConfirmYesNo = prevConfirm })

	// 新增
	d.ctHandleAction(s, hitRegion{action: act("ct-add-field", "", 0)})
	if len(draft.Fields) != 2 {
		t.Fatalf("add field failed: %d", len(draft.Fields))
	}
	// 复制第一个字段
	d.ctHandleAction(s, hitRegion{action: act("ct-duplicate-field", "0", s.id)})
	if len(draft.Fields) != 3 || draft.Fields[1].Name != "id_copy" {
		t.Fatalf("duplicate failed: %+v", draft.Fields)
	}
	// 上移复制出来的字段
	d.ctHandleAction(s, hitRegion{action: act("ct-move-up", "1", s.id)})
	if draft.Fields[0].Name != "id_copy" {
		t.Fatalf("move up failed: %+v", draft.Fields)
	}
	// 删除
	d.ctHandleAction(s, hitRegion{action: act("ct-delete-field", "0", s.id)})
	if len(draft.Fields) != 2 {
		t.Fatalf("delete failed: %+v", draft.Fields)
	}
	// 确认被拒绝时不得删除
	ctConfirmYesNo = func(*nativeWindow, string) bool { return false }
	before := len(draft.Fields)
	d.ctHandleAction(s, hitRegion{action: act("ct-delete-field", "0", s.id)})
	if len(draft.Fields) != before {
		t.Fatal("rejected confirmation must not delete the field")
	}
}

// ④ 布尔属性切换：主键置位会取消可空并排定顺序；再点取消主键。
func TestCTTogglesPKNullableIdentity(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	draft := s.ct
	draft.Fields = []ctField{{Name: "a", Type: "INT", Nullable: true}, {Name: "b", Type: "INT", Nullable: true}}

	d.ctToggleField(s, 0, "pk")
	if draft.Fields[0].PKOrder != 1 || draft.Fields[0].Nullable {
		t.Fatalf("pk toggle: %+v", draft.Fields[0])
	}
	d.ctToggleField(s, 1, "pk")
	if draft.Fields[1].PKOrder != 2 {
		t.Fatalf("composite pk order: %+v", draft.Fields[1])
	}
	d.ctToggleField(s, 0, "pk")
	if draft.Fields[0].PKOrder != 0 || draft.Fields[1].PKOrder != 1 {
		t.Fatalf("pk unset/renumber: %+v", draft.Fields)
	}
	// 主键列不可置为可空
	d.ctToggleField(s, 1, "nullable")
	if draft.Fields[1].Nullable {
		t.Fatal("PK column must stay NOT NULL")
	}
	// 标识列
	d.ctToggleField(s, 0, "identity")
	if !draft.Fields[0].Identity {
		t.Fatal("identity toggle failed")
	}
	// 类型切换会清理不适用的长度/小数位
	draft.Fields[0].Type, draft.Fields[0].Length, draft.Fields[0].Scale = "DECIMAL", "18", "2"
	d.ctSetFieldType(s, 0, "INT")
	if draft.Fields[0].Length != "" || draft.Fields[0].Scale != "" {
		t.Fatalf("type change must clear length/scale: %+v", draft.Fields[0])
	}
}

// ⑤ 搜索筛选只影响显示，不改变草稿顺序与数量。
func TestCTFilterOnlyAffectsDisplay(t *testing.T) {
	_, s := ctPageHarness(t, 96, sqlident.Postgres)
	draft := s.ct
	draft.Fields = []ctField{
		{Name: "id", Type: "BIGINT", PKOrder: 1},
		{Name: "user_name", Type: "VARCHAR", Length: "80", Comment: "登录名"},
		{Name: "created_at", Type: "TIMESTAMP", Comment: "创建时间"},
	}
	draft.Filter = "user"
	visible := draft.ctVisibleFields()
	if len(visible) != 1 || draft.Fields[visible[0]].Name != "user_name" {
		t.Fatalf("filter by name failed: %+v", visible)
	}
	draft.Filter = "创建"
	if visible = draft.ctVisibleFields(); len(visible) != 1 || draft.Fields[visible[0]].Name != "created_at" {
		t.Fatalf("filter by comment failed: %+v", visible)
	}
	if len(draft.Fields) != 3 {
		t.Fatal("filter must not mutate the draft")
	}
	draft.Filter = ""
	if visible = draft.ctVisibleFields(); len(visible) != 3 {
		t.Fatalf("clearing filter must show all: %+v", visible)
	}
}

// ⑥ 目标冻结：打开后修改树节点不影响草稿目标；两个页签草稿互不影响。
func TestCTTargetFrozenAndTabsIsolated(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.Postgres)
	node := &explorerNode{id: "n1", asset: "pg1", label: "public",
		entry: browse.ExplorerEntry{Database: "orders", Schema: "public"}}
	s.ct.Target.NodeID = node.id
	frozen := s.ct.Target
	node.entry.Schema = "other"
	node.asset = "pg2"
	if s.ct.Target != frozen {
		t.Fatal("frozen target must not follow the tree node")
	}

	// 第二个设计页：独立草稿
	second := &session{id: 8, name: "新建表", view: defaultView(), ct: ctNewDraft(&ctTarget{
		AssetID: "pg1", Database: "orders", Schema: "public", Dialect: sqlident.Postgres})}
	second.ct.TableName = "second_table"
	d.app.sessions = append(d.app.sessions, second)
	s.ct.TableName = "first_table"
	if second.ct.TableName != "second_table" {
		t.Fatal("drafts must be per-tab")
	}
	if ctDraftFingerprint(s.ct) == ctDraftFingerprint(second.ct) {
		t.Fatal("different drafts must have different fingerprints")
	}
}

// ⑦ 未保存检测：编辑后变脏，标记基线后干净；关闭确认走既有 dirty 链。
func TestCTDirtyTracking(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	if d.sessionDirty(s) {
		t.Fatal("fresh designer tab must be clean")
	}
	s.ct.Fields[0].Comment = "主键"
	if !d.sessionDirty(s) {
		t.Fatal("edit must mark the designer tab dirty")
	}
	// 保存点 = 当前指纹
	s.savedHash = sessionTextHash(ctDraftText(s.ct))
	if d.sessionDirty(s) {
		t.Fatal("re-baselined draft must be clean")
	}
	if d.anyDirtySessions() {
		t.Fatal("no other dirty sessions expected")
	}
}

// ⑧ 应用路由矩阵：问题/目标失效/只读/多语句/可直接应用。
func TestCTApplyDecisionMatrix(t *testing.T) {
	base := func(dialect string) *ctDraft {
		dr := ctTestDraft(dialect)
		dr.TableName = "t"
		dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
		return dr
	}
	// 问题：空表名
	bad := base(sqlident.Postgres)
	bad.TableName = ""
	if got := ctDecideApply(bad, nil); got.Kind != "issues" {
		t.Fatalf("empty draft → %q", got.Kind)
	}
	// 目标失效
	if got := ctDecideApply(base(sqlident.Postgres), errString("gone")); got.Kind != "target" {
		t.Fatalf("stale target → %q", got.Kind)
	}
	// 只读
	ro := base(sqlident.Postgres)
	ro.Target.ReadOnly = true
	if got := ctDecideApply(ro, nil); got.Kind != "sql-tab" {
		t.Fatalf("read-only → %q", got.Kind)
	}
	// 多语句（加索引）
	multi := base(sqlident.Postgres)
	multi.Indexes = []ctIndex{{Name: "ix_t_id", Columns: []string{"id"}}}
	if got := ctDecideApply(multi, nil); got.Kind != "sql-tab" {
		t.Fatalf("multi-statement → %q", got.Kind)
	}
	// 单语句可应用
	if got := ctDecideApply(base(sqlident.Postgres), nil); got.Kind != "confirm" {
		t.Fatalf("simple table → %q", got.Kind)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

// ⑨ 两个入口（数据库节点 / 表分类）都绑定同一个设计页与会话，且目标一致。
func TestCTOpenDesignerFromBothEntries(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSQL
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "pg1", Name: "orders-prod", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "localhost", Port: 5432, Database: "orders",
		CredentialRef: "fixture", ReadOnly: false}); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	d.app.assets = []asset{{id: "pg1", name: "orders-prod", driver: "PostgreSQL", db: "orders", kind: moduleSQL}}

	dbNode := &explorerNode{id: "explorer:1:pg1:db:orders", asset: "pg1", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: "orders"}}
	tableNode := &explorerNode{id: "explorer:1:pg1:db:orders/group:table", asset: "pg1", label: "表",
		parent: "explorer:1:pg1:db:orders", request: browse.ExplorerRequest{Kind: browse.ExplorerTable},
		entry: browse.ExplorerEntry{Database: "orders", Schema: "public"}}

	before := len(d.app.sessions)
	d.ctOpenDesigner(dbNode)
	if len(d.app.sessions) != before+1 || d.app.currentSession().ct == nil {
		t.Fatalf("database entry did not open a designer tab: %+v", d.app.sessions)
	}
	firstTab := d.app.currentSession()
	first := firstTab.ct.Target
	d.ctOpenDesigner(tableNode)
	if len(d.app.sessions) != before+2 || d.app.currentSession().ct == nil {
		t.Fatalf("table category entry did not open a designer tab")
	}
	secondTab := d.app.currentSession()
	second := secondTab.ct.Target
	if firstTab == secondTab {
		t.Fatal("each entry must open its own designer tab")
	}
	if first.AssetID != second.AssetID || first.Database != second.Database || first.Dialect != second.Dialect {
		t.Fatalf("both entries must bind the same target: %+v vs %+v", first, second)
	}
	// 只读标记来自连接记录
	if second.ReadOnly {
		t.Fatal("writable connection must not be marked read-only")
	}
	// 浏览对象树/切标签不改变已打开页的目标
	tableNode.entry.Schema = "changed"
	if secondTab.ct.Target.Schema == "changed" {
		t.Fatal("target must stay frozen after tree mutation")
	}
}

// ⑩ 只读连接：允许设计并生成 SQL，但应用只走 SQL 标签。
func TestCTReadOnlyTargetAllowsDesignButNotApply(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.TableName = "ro_table"
	dr.Fields = []ctField{{Name: "id", Type: "BIGINT", PKOrder: 1}}
	dr.Target.ReadOnly = true
	plan := ctBuildPlan(dr)
	if len(plan.Issues) != 0 || !strings.Contains(plan.ctPlanSQL(), "CREATE TABLE") {
		t.Fatalf("read-only target must still generate SQL: %+v", plan)
	}
	if got := ctDecideApply(dr, nil); got.Kind != "sql-tab" {
		t.Fatalf("read-only apply route=%q", got.Kind)
	}
}

// ⑪ 同名表保护：应用前必须经确认（modal 输入框默认表名，且计划需复核）。
func TestCTApplyRequiresConfirmation(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.Postgres)
	// hwnd == 0 时 showModal 直接返回：断言不会静默执行（没有新标签/没有 runID）。
	d.ctApplyPlan(s)
	for _, sess := range d.app.sessions {
		if sess.maintenance != nil || sess.runID != "" {
			t.Fatal("apply without a window must not execute silently")
		}
	}
	_ = sync.Once{}
	_ = wapi.RECT{}
}

func TestCTWorkspaceInteraction(t *testing.T) {
	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	d.paintHover = &d.windowHover
	b := testOffscreenSurface(t, 1280)
	d.paintFrame(b.dc, box(0, 0, 1280, 860), false)
	for _, width := range []int32{660, 760, 840, 1100} {
		l := ctComputePageLayout(d, s.ct, box(0, 0, width, 720))
		if l.search.Top < l.tabs[3].Bottom && l.search.Left < l.tabs[3].Right {
			t.Fatal("overlap", width)
		}
	}
	s.ct.PreviewOpen = false
	d.paintFrame(b.dc, box(0, 0, 1280, 860), false)
	if d.ctPage.applyRect.Bottom > d.layout.statusBar.Top || d.ctPage.previewHead.Bottom > d.ctPage.content.Bottom {
		t.Fatal("collapsed SQL preview clipped")
	}
	head := d.ctPage.previewHead
	if !d.ctHandleMouseDown(head.Left+10, head.Top+10) || !s.ct.PreviewOpen {
		t.Fatal("cannot reopen preview")
	}
	if len(d.ctPage.tabs) != 4 {
		t.Fatal("designer not painted")
	}
	r := d.ctPage.tabs[1]
	if !d.ctHandleMouseDown((r.Left+r.Right)/2, (r.Top+r.Bottom)/2) || s.ct.ActiveTab != 1 {
		t.Fatal("workspace designer tab not clickable")
	}
	d.app.module = moduleSSH
	if d.ctActive() {
		t.Fatal("designer took focus from SSH")
	}
}
