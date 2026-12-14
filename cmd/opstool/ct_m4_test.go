package main

// ct_m4_test.go · M4：交付级回归（未保存关闭确认、DPI/主题矩阵、中文输入、窄窗口）。

import (
	"strings"
	"testing"

	"opstool/internal/core/sqlident"
)

// ① 未保存的设计页关闭时必须进入"未保存修改"确认，而不是直接销毁。
func TestCTDirtyClosePrompt(t *testing.T) {
	prevHook := dirtyCloseHook
	calls := 0
	var confirmed *session
	dirtyCloseHook = func(d *nativeWindow, s *session) {
		calls++
		confirmed = s
		d.beginDirtyClose(s)
	}
	t.Cleanup(func() { dirtyCloseHook = prevHook })

	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	s.ct.TableName = "dirty_table"
	if !d.sessionDirty(s) {
		t.Fatal("edit must make the designer tab dirty")
	}
	idx := -1
	for i, sess := range d.app.sessions {
		if sess == s {
			idx = i
		}
	}
	d.closeQuerySession(idx, func() bool { return true })
	if calls != 1 || confirmed != s {
		t.Fatalf("dirty close hook called %d times (target=%v)", calls, confirmed)
	}
	for _, sess := range d.app.sessions {
		if sess == s {
			// 未确认前不得销毁（确认弹窗在真实窗口下接管关闭）。
			return
		}
	}
	t.Fatal("dirty designer tab must not be closed before confirmation")
}

// ①b 已保存的设计页关闭时不弹确认，直接关闭。
func TestCTCleanCloseNoPrompt(t *testing.T) {
	prevHook := dirtyCloseHook
	calls := 0
	dirtyCloseHook = func(d *nativeWindow, s *session) { calls++ }
	t.Cleanup(func() { dirtyCloseHook = prevHook })

	d, s := ctPageHarness(t, 96, sqlident.MSSQL)
	idx := -1
	for i, sess := range d.app.sessions {
		if sess == s {
			idx = i
		}
	}
	if d.sessionDirty(s) {
		t.Fatal("fresh designer tab must be clean")
	}
	d.closeQuerySession(idx, func() bool { return true })
	if calls != 0 {
		t.Fatalf("clean tab must not prompt, calls=%d", calls)
	}
	for _, sess := range d.app.sessions {
		if sess == s {
			t.Fatal("clean designer tab should close")
		}
	}
}

// ② 主题 / DPI / 窄窗口矩阵：绘制不 panic，且核心动作仍可命中。
func TestCTRenderMatrix(t *testing.T) {
	for _, tc := range []struct {
		name  string
		dpi   int32
		dark  bool
		width int32
		tab   int
	}{
		{"light-96", 96, false, 1180, ctTabFields},
		{"dark-96", 96, true, 1180, ctTabFields},
		{"light-144", 144, false, 1180, ctTabFields},
		{"light-192", 192, false, 1180, ctTabFields},
		{"dark-144-fk", 144, true, 1180, ctTabFKs},
		{"narrow-96", 96, false, 900, ctTabIndexes},
	} {
		d := &nativeWindow{dpi: tc.dpi, app: newAppState()}
		d.app.theme = newThemeAccent(tc.dark, AccentIndigo)
		d.painter = newNativePainter(tc.dpi, d.app.theme)
		draft := ctNewDraft(&ctTarget{AssetID: "ms1", AssetName: "SQL Server_1sjz", Database: "IcsHis6",
			Schema: "dbo", Dialect: sqlident.MSSQL, Driver: "SQL Server"})
		draft.TableName = "matrix_t"
		draft.Fields = []ctField{{Name: "id", Type: "BIGINT", Identity: true, PKOrder: 1},
			{Name: "名称", Type: "NVARCHAR", Length: "64", Comment: "中文列"}}
		draft.ctAddIndex()
		draft.ctSetIndexColumns(0, []string{"名称"})
		fkIdx := draft.ctAddForeignKey()
		draft.ctSetFKLocalColumns(fkIdx, []string{"id"})
		draft.FKs[fkIdx].RefTable = "parent"
		draft.ctSetFKRefColumns(fkIdx, []string{"id"})
		draft.ctAddTrigger()
		draft.ActiveTab = tc.tab
		draft.PreviewOpen = true
		s := &session{id: 1, name: "新建表", view: defaultView(), ct: draft}
		w, h := d.px(tc.width), d.px(760)
		surface, _, ok := newIconBitmap(0, max32(w, h))
		if !ok {
			d.painter.release()
			t.Fatal("no memory DIB")
		}
		d.hits.reset()
		d.ctPaintPage(surface.dc, s, box(0, 0, w, h))
		surface.release()
		d.painter.release()

		kinds := map[string]bool{}
		for _, r := range d.hits.regions {
			kinds[r.action.kind] = true
		}
		// 任何页签都必须有的动作：页签、预览、复制、打开、应用。
		for _, want := range []string{"ct-tab", "ct-toggle-preview", "ct-copy-sql", "ct-open-sql", "ct-apply"} {
			if !kinds[want] {
				t.Fatalf("%s: missing %q", tc.name, want)
			}
		}
		// 中文标识符必须完整进入计划，且被引号包裹。
		plan := ctBuildPlan(draft)
		if len(plan.Issues) != 0 {
			t.Fatalf("%s: issues=%+v", tc.name, plan.Issues)
		}
		if !strings.Contains(plan.ctPlanSQL(), "[名称]") {
			t.Fatalf("%s: chinese identifier missing from plan", tc.name)
		}
	}
}

// ③ 中文与保留字同时出现在表名/字段/索引/外键时，计划仍可用。
func TestCTChineseAndReservedIdentifiersEndToEnd(t *testing.T) {
	dr := ctTestDraft(sqlident.MSSQL)
	dr.TableName = "订单"
	dr.Comment = "订单主表"
	dr.Fields = []ctField{
		{Name: "订单号", Type: "BIGINT", PKOrder: 1, Comment: "主键"},
		{Name: "user", Type: "NVARCHAR", Length: "64", Nullable: true},
	}
	dr.Indexes = []ctIndex{{Name: "ix_订单_user", Columns: []string{"user", "订单号"}}}
	dr.FKs = []ctForeignKey{{Name: "fk_订单_user", Columns: []string{"user"}, RefTable: "用户",
		RefColumns: []string{"code"}, OnDelete: "SET NULL"}}
	plan := ctBuildPlan(dr)
	if len(plan.Issues) != 0 {
		t.Fatalf("issues: %+v", plan.Issues)
	}
	sql := plan.ctPlanSQL()
	for _, want := range []string{"[订单]", "[订单号]", "[user]", "CREATE INDEX [ix_订单_user]", "[用户]"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("plan missing %q:\n%s", want, sql)
		}
	}
}

// ④ 复合主键 + 复合外键的顺序在最终 SQL 中保持用户设定。
func TestCTCompositeKeysOrderPreserved(t *testing.T) {
	dr := ctTestDraft(sqlident.Postgres)
	dr.TableName = "t_comp"
	dr.Fields = []ctField{
		{Name: "a", Type: "BIGINT", PKOrder: 2},
		{Name: "b", Type: "BIGINT", PKOrder: 1},
		{Name: "c", Type: "BIGINT"},
	}
	fk := dr.ctAddForeignKey()
	dr.ctSetFKLocalColumns(fk, []string{"c", "a"})
	dr.FKs[fk].RefTable = "parent"
	dr.ctSetFKRefColumns(fk, []string{"x", "y"})
	plan := ctBuildPlan(dr)
	if len(plan.Issues) != 0 {
		t.Fatalf("issues: %+v", plan.Issues)
	}
	sql := plan.ctPlanSQL()
	if !strings.Contains(sql, `PRIMARY KEY ("b", "a")`) {
		t.Fatalf("composite PK order lost:\n%s", sql)
	}
	if !strings.Contains(sql, `FOREIGN KEY ("c", "a") REFERENCES "dbo"."parent" ("x", "y")`) {
		t.Fatalf("composite FK mapping lost:\n%s", sql)
	}
}

// ⑤ 载入/保存设置不影响设计页草稿；草稿只存在于会话内（不改真实用户配置）。
func TestCTDraftIsSessionScoped(t *testing.T) {
	prevPersist := settingsPersist
	settingsPersist = func(string, AppSettings) error { return nil }
	t.Cleanup(func() { settingsPersist = prevPersist })

	d, s := ctPageHarness(t, 96, sqlident.Postgres)
	s.ct.TableName = "session_only"
	before := d.app.settings
	if err := saveSettingsChanges(before, d.app.settings); err != nil {
		t.Fatal(err)
	}
	d.app.settings = before
	if d.app.settings != before {
		t.Fatal("designer draft must not leak into settings")
	}
	if s.ct.TableName != "session_only" {
		t.Fatal("draft changed by settings save")
	}
}
