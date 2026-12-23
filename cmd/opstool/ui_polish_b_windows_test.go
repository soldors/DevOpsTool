package main

import (
	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"strings"
	"testing"
)

func TestUIPolishBAuditProjection(t *testing.T) {
	var rows []historyEntry
	for _, tc := range []struct {
		module audit.Module
		state  string
		kind   core.ErrorKind
		want   status
	}{
		{audit.ModuleSSH, "closed", "", statusDone},
		{audit.ModuleSSH, "closed", core.ErrCanceled, statusDone},
		{audit.ModuleSSH, "closed", core.ErrAuth, statusFailed},
		{audit.ModuleSSH, "closed", core.ErrTimeout, statusFailed},
		{audit.ModuleAPI, "failed", core.ErrCanceled, statusCanceled},
		{audit.ModuleSQL, "failed", core.ErrCanceled, statusCanceled},
		{audit.ModuleSQL, string(core.RunTimedOut), core.ErrTimeout, statusTimeout},
	} {
		rec := audit.Record{Module: tc.module, State: tc.state, ErrorKind: tc.kind, Message: "会话由本地关闭"}
		h := auditProjection(rec)
		if h.status != tc.want || h.detail != rec.Message || h.rawState != tc.state || h.errorKind != tc.kind {
			t.Fatalf("%+v -> %+v", tc, h)
		}
		rows = append(rows, h)
	}
	m := auditTotals(rows)
	if m["success"] != 2 || m["failed"] != 2 || m["cancel"] != 3 || m["errors"] != 3 {
		t.Fatal(m)
	}
}

func TestUIPolishBTraceStateAndActions(t *testing.T) {
	for _, tc := range []struct {
		state      tracerRunStatus
		title, sub string
	}{
		{tracerRecording, "等待事件…", "正在实时监听"}, {tracerPaused, "采集已暂停", "恢复事件接收"}, {tracerStopped, "追踪已停止", "开始"}, {tracerIdle, "等待事件…", "双击"},
	} {
		title, sub := tracerEmptyText(tc.state)
		if title != tc.title || !strings.Contains(sub, tc.sub) {
			t.Fatal(tc, title, sub)
		}
	}
	sess := &tracerSession{engine: tracer.EngineOracle, mode: tracer.ModeSQLV, impl: &tracer.OracleEngine{}}
	ev := tracer.TraceEvent{SQL: "select :id from dual", SQLID: "abc", InstanceID: 1}
	for _, action := range tracerDetailActionDefs {
		if tracerActionEnabled(action.kind, sess, ev, false) || tracerActionEnabled(action.kind, sess, tracer.TraceEvent{}, true) {
			t.Fatal(action.kind)
		}
		bind := action.kind == "tracer-copy-sql-params" || action.kind == "tracer-sql-preview-toggle"
		if tracerActionEnabled(action.kind, sess, ev, true) == bind {
			t.Fatal(action.kind)
		}
	}
	ev.Params = []tracer.Param{{}}
	if !tracerActionEnabled("tracer-copy-sql-params", sess, ev, true) || !tracerActionEnabled("tracer-sql-preview-toggle", sess, ev, true) {
		t.Fatal("missing Oracle bind actions")
	}
	sess.impl = nil
	if tracerActionEnabled("tracer-explain", sess, ev, true) {
		t.Fatal("stopped Oracle plan enabled")
	}
}

func TestUIPolishBLayout(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		d := &nativeWindow{dpi: dpi}
		px := d.px
		cols := []tracerColumn{{right: true}, {}}
		a := tracerCellRect(0, 0, px(80), px(30), cols, 0, px)
		b := tracerCellRect(px(80), 0, px(96), px(30), cols, 1, px)
		if b.Left-a.Right < px(19) {
			t.Fatal(dpi, a, b)
		}
		for _, dir := range []bool{true, false} {
			for _, height := range []int32{24, 32} {
				r := box(px(12), px(20), px(240), px(height))
				c, badge := sftpPaintRowLayout(r, px(height), dir, px)
				if c.name.Left-badge.Right < px(7) || badge.Bottom > r.Bottom || c.name.Right <= c.name.Left {
					t.Fatal(dpi, c, badge)
				}
			}
		}
	}
}

func TestUIPolishBAssetsAndAPI(t *testing.T) {
	for _, dpi := range []int32{96, 192} {
		d, dc, surface, _ := tracerToolbarTestWindow(t, dpi, 800)
		defer surface.release()
		px := d.px
		for _, dark := range []bool{false, true} {
			d.app.theme = newTheme(dark)
			d.painter.release()
			d.painter = newNativePainter(dpi, d.app.theme)
			d.hits.reset()
			side := box(0, px(40), px(268), px(520))
			d.paintAssetsSidebar(dc, side)
			field := d.sidebarFilter.assetField
			if field.Top != side.Top+px(40)+px(10) {
				t.Fatal(field)
			}
			var search bool
			for _, h := range d.hits.regions {
				if h.action.kind == "inv-search" && h.rect == field {
					search = true
				}
			}
			if !search {
				t.Fatal("asset EDIT and search hit differ")
			}
			for _, headers := range []bool{false, true} {
				d.hits.reset()
				d.paintAPIKeyValues(dc, box(0, 0, px(480), px(180)), headers)
				prefix := "api-p"
				if headers {
					prefix = "api-h"
				}
				var count int
				for _, h := range d.hits.regions {
					if h.action.kind == prefix+"key" || h.action.kind == prefix+"val" {
						count++
					}
				}
				if count < 2 {
					t.Fatal("API input hits missing", headers)
				}
			}
		}
	}
}
