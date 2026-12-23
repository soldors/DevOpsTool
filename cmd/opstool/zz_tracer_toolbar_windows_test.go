package main

// zz_tracer_toolbar_windows_test.go · 追踪工具栏与 SQL 详情标题栏响应式回归。
//
// 覆盖 96/120/144/192 DPI 与 360/540/800/1400 逻辑像素主区宽度：
// 单行/双行高度一致、命中区域不重叠、文字不被截断、窄屏短页签与更多菜单可达。

import (
	"fmt"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
)

const (
	tracerToolbarTestLogicalWideH = 44
	tracerToolbarTestLogicalTwoH  = 78
)

func tracerToolbarTestWindow(t *testing.T, dpi, widthLogical int32) (*nativeWindow, uintptr, paintBuffer, int32) {
	t.Helper()
	d := tracerTestWindow(t)
	d.dpi = dpi
	d.app.theme = newTheme(false)
	d.painter.release()
	d.painter = newNativePainter(dpi, d.app.theme)

	sess := d.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
	sess.connName = "orders-ms"
	ev := msEvent(51, 900, "select * from orders where id=1")
	ev.Schema = "dbo"
	sess.ring.Append(ev)
	d.app.tracer.filter = tracer.FilterSpec{
		SlowOnly: true, SlowMS: 500, MinDurationMS: 500,
		AppName: "WardApp.exe", Schema: "dbo", Databases: []string{"Orders"},
	}
	d.app.tracer.follow = false
	d.app.tracer.selected = 0

	physicalW := d.px(widthLogical)
	edge := max(d.px(1400), physicalW+d.px(20))
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no DIB")
	}
	return d, surface.dc, surface, physicalW
}

func tracerToolbarPeerKinds() map[string]bool {
	return map[string]bool{
		"tracer-start": true, "tracer-pause": true, "tracer-resume": true,
		"tracer-stop": true, "tracer-mode": true, "tracer-clear": true,
		"tracer-follow": true, "tracer-snapshot": true, "tracer-export": true,
		"tracer-toolbar-more": true, "tracer-quick-search": true,
		"tracer-threshold2": true, "tracer-slow-toggle": true, "tracer-advanced": true,
	}
}

func tracerDetailPeerKinds() map[string]bool {
	return map[string]bool{
		"tracer-detail-tab": true, "tracer-copy-sql": true, "tracer-format": true,
		"tracer-copy-sql-params": true, "tracer-sql-preview-toggle": true,
		"tracer-open-sql": true, "tracer-explain": true, "tracer-detail-more": true,
	}
}

func tracerCollectPeerHits(d *nativeWindow, kinds map[string]bool) []hitRegion {
	var out []hitRegion
	for _, h := range d.hits.regions {
		if kinds[h.action.kind] {
			out = append(out, h)
		}
	}
	return out
}

func tracerRectOverlap(a, b wapi.RECT) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

func tracerAssertNoOverlap(t *testing.T, hits []hitRegion, scope string, bounds wapi.RECT) {
	t.Helper()
	for i := range hits {
		a := hits[i]
		if a.rect.Left < bounds.Left || a.rect.Right > bounds.Right ||
			a.rect.Top < bounds.Top || a.rect.Bottom > bounds.Bottom {
			t.Fatalf("%s 命中越界: %s %+v bounds=%+v", scope, a.action.kind, a.rect, bounds)
		}
		for j := i + 1; j < len(hits); j++ {
			b := hits[j]
			if tracerRectOverlap(a.rect, b.rect) {
				t.Fatalf("%s 命中重叠: %s %+v <> %s %+v", scope,
					a.action.kind, a.rect, b.action.kind, b.rect)
			}
		}
	}
}

func tracerHitByKind(hits []hitRegion, kind string) (hitRegion, bool) {
	for _, h := range hits {
		if h.action.kind == kind {
			return h, true
		}
	}
	return hitRegion{}, false
}

// TestTracerToolbarResponsiveHitLayout 校验不同 DPI/宽度下的行数、可达动作与命中不重叠。
func TestTracerToolbarResponsiveHitLayout(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, width := range []int32{360, 540, 800, 1400} {
			dpi, width := dpi, width
			t.Run(fmt.Sprintf("dpi%d-w%d", dpi, width), func(t *testing.T) {
				d, dc, surface, physicalW := tracerToolbarTestWindow(t, dpi, width)
				defer surface.release()

				wantLogical := int32(tracerToolbarTestLogicalTwoH)
				if width >= tracerToolbarWideMin {
					wantLogical = tracerToolbarTestLogicalWideH
				}
				gotH := d.tracerToolbarHeight(physicalW)
				if want := d.px(wantLogical); gotH != want {
					t.Fatalf("工具栏高度=%d want %d（dpi=%d 宽度=%d）", gotH, want, dpi, width)
				}

				bar := box(0, d.px(40), physicalW, gotH)
				d.hits.reset()
				d.paintTracerToolbar(dc, bar)
				hits := tracerCollectPeerHits(d, tracerToolbarPeerKinds())

				for _, kind := range []string{"tracer-stop", "tracer-quick-search"} {
					if _, ok := tracerHitByKind(hits, kind); !ok {
						t.Fatalf("缺少 %s: %v", kind, tracerHitKinds(hits))
					}
				}
				if _, ok := tracerHitByKind(hits, "tracer-pause"); !ok {
					if _, ok := tracerHitByKind(hits, "tracer-start"); !ok {
						t.Fatalf("开始/暂停均缺失: %v", tracerHitKinds(hits))
					}
				}
				if _, ok := tracerHitByKind(hits, "tracer-threshold2"); !ok {
					t.Fatalf("耗时筛选不可达: %v", tracerHitKinds(hits))
				}

				_, hasMore := tracerHitByKind(hits, "tracer-toolbar-more")
				if width < tracerToolbarWideMin {
					if !hasMore {
						t.Fatalf("窄屏缺少更多按钮: %v", tracerHitKinds(hits))
					}
				} else {
					if hasMore {
						t.Fatalf("宽屏不应出现更多按钮: %v", tracerHitKinds(hits))
					}
					for _, kind := range []string{
						"tracer-mode", "tracer-clear", "tracer-follow", "tracer-snapshot",
						"tracer-export", "tracer-slow-toggle", "tracer-advanced",
					} {
						if _, ok := tracerHitByKind(hits, kind); !ok {
							t.Fatalf("宽屏缺少 %s: %v", kind, tracerHitKinds(hits))
						}
					}
				}
				if width >= 540 {
					for _, kind := range []string{"tracer-slow-toggle", "tracer-advanced"} {
						if _, ok := tracerHitByKind(hits, kind); !ok {
							t.Fatalf("宽度 %d 缺少 %s: %v", width, kind, tracerHitKinds(hits))
						}
					}
				}

				tracerAssertNoOverlap(t, hits, "工具栏", bar)
			})
		}
	}
}

// TestTracerToolbarPrimaryStateActions 校验开始/暂停/继续/停止仍按会话状态启停。
func TestTracerToolbarPrimaryStateActions(t *testing.T) {
	cases := []struct {
		name    string
		status  tracerRunStatus
		present []string
		absent  []string
	}{
		{"recording", tracerRecording, []string{"tracer-pause", "tracer-stop"}, []string{"tracer-start", "tracer-resume"}},
		{"paused", tracerPaused, []string{"tracer-start", "tracer-resume", "tracer-stop"}, []string{"tracer-pause"}},
		{"stopped", tracerStopped, []string{"tracer-start"}, []string{"tracer-pause", "tracer-resume", "tracer-stop"}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			d, dc, surface, physicalW := tracerToolbarTestWindow(t, 96, 800)
			defer surface.release()
			d.app.tracer.activeSession().status = tc.status
			d.hits.reset()
			d.paintTracerToolbar(dc, box(0, 0, physicalW, d.tracerToolbarHeight(physicalW)))
			hits := tracerCollectPeerHits(d, tracerToolbarPeerKinds())
			for _, kind := range tc.present {
				if _, ok := tracerHitByKind(hits, kind); !ok {
					t.Fatalf("%s 缺少 %s: %v", tc.name, kind, tracerHitKinds(hits))
				}
			}
			for _, kind := range tc.absent {
				if _, ok := tracerHitByKind(hits, kind); ok {
					t.Fatalf("%s 不应出现 %s: %v", tc.name, kind, tracerHitKinds(hits))
				}
			}
		})
	}
}

func tracerHitKinds(hits []hitRegion) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, fmt.Sprintf("%s@%d,%d-%d,%d", h.action.kind,
			h.rect.Left, h.rect.Top, h.rect.Right, h.rect.Bottom))
	}
	return out
}

// TestTracerToolbarDetailHeaderResponsive 校验四页签、窄屏短标题/更多按钮与不重叠。
func TestTracerToolbarDetailHeaderResponsive(t *testing.T) {
	fullLabels := []string{"SQL 详情", "绑定参数 / 上下文", "Top SQL 聚合", "阻塞 / 属性"}
	shortLabels := []string{"SQL", "参数", "Top SQL", "阻塞"}

	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, width := range []int32{360, 540, 800, 1400} {
			dpi, width := dpi, width
			t.Run(fmt.Sprintf("dpi%d-w%d", dpi, width), func(t *testing.T) {
				d, dc, surface, physicalW := tracerToolbarTestWindow(t, dpi, width)
				defer surface.release()

				head := box(0, d.px(40), physicalW, d.px(34))
				d.hits.reset()
				d.paintTracerDetailHeader(dc, head)
				hits := tracerCollectPeerHits(d, tracerDetailPeerKinds())

				labels := make([]string, 4)
				tabs := 0
				for _, h := range hits {
					if h.action.kind != "tracer-detail-tab" {
						continue
					}
					tabs++
					if h.action.n < 0 || h.action.n >= 4 {
						t.Fatalf("页签索引越界: %+v", h)
					}
					labels[h.action.n] = h.label
					if got := h.rect.Right - h.rect.Left; got < textWidth(dc, d.painter.body, h.label) {
						t.Fatalf("页签 %q 被截断: 宽=%d 文字=%d", h.label, got,
							textWidth(dc, d.painter.body, h.label))
					}
				}
				if tabs != 4 {
					t.Fatalf("页签数量=%d want 4: %v", tabs, tracerHitKinds(hits))
				}

				wantLabels := fullLabels
				if width < 540 {
					wantLabels = shortLabels
				}
				for i := range wantLabels {
					if labels[i] != wantLabels[i] {
						t.Fatalf("宽度 %d 页签[%d]=%q want %q（全部=%v）", width, i, labels[i],
							wantLabels[i], labels)
					}
				}

				_, hasMore := tracerHitByKind(hits, "tracer-detail-more")
				if width >= tracerToolbarWideMin {
					if hasMore {
						t.Fatalf("宽屏详情不应出现更多按钮: %v", tracerHitKinds(hits))
					}
					for _, a := range tracerDetailActionDefs {
						h, ok := tracerHitByKind(hits, a.kind)
						if a.kind == "tracer-copy-sql-params" || a.kind == "tracer-sql-preview-toggle" {
							if ok {
								t.Fatalf("SQL Server 不应注册带参操作 %s", a.kind)
							}
							continue
						}
						if !ok {
							t.Fatalf("宽屏详情缺少 %s: %v", a.kind, tracerHitKinds(hits))
						}
						if got, want := h.rect.Right-h.rect.Left,
							textWidth(dc, d.painter.status, a.glyph+" "+a.label); got < want {
							t.Fatalf("动作 %s 被截断: 宽=%d want>=%d", a.kind, got, want)
						}
					}
				} else {
					if !hasMore {
						t.Fatalf("窄屏详情缺少更多按钮: %v", tracerHitKinds(hits))
					}
					for _, a := range tracerDetailActionDefs {
						if _, ok := tracerHitByKind(hits, a.kind); ok {
							t.Fatalf("窄屏详情不应直接绘制 %s", a.kind)
						}
					}
					h, _ := tracerHitByKind(hits, "tracer-detail-more")
					if got := h.rect.Right - h.rect.Left; got < textWidth(dc, d.painter.status, "更多")+d.px(18) {
						t.Fatalf("更多按钮过窄: %d", got)
					}
				}

				tracerAssertNoOverlap(t, hits, "详情标题栏", head)
			})
		}
	}
}

// TestTracerToolbarOverflowMenuActions 校验更多菜单能触发原动作。
func TestTracerToolbarOverflowMenuActions(t *testing.T) {
	d, dc, surface, physicalW := tracerToolbarTestWindow(t, 96, 360)
	defer surface.release()

	bar := box(0, 0, physicalW, d.tracerToolbarHeight(physicalW))
	d.hits.reset()
	d.paintTracerToolbar(dc, bar)
	if _, ok := tracerHitByKind(tracerCollectPeerHits(d, tracerToolbarPeerKinds()), "tracer-toolbar-more"); !ok {
		t.Fatal("窄屏未绘制更多按钮")
	}
	if !d.tracerToolbarAction(act("tracer-toolbar-more", "", 0)) {
		t.Fatal("更多动作未处理")
	}
	if !d.explorerMenu.open {
		t.Fatal("更多菜单未打开")
	}
	kinds := tracerFilterMenuKinds(d)
	for _, kind := range []string{
		"tracer-mode", "tracer-clear", "tracer-follow", "tracer-snapshot", "tracer-export",
		"tracer-threshold2", "tracer-slow-toggle", "tracer-advanced",
	} {
		if _, ok := kinds[kind]; !ok {
			t.Fatalf("更多菜单缺少 %s: %v", kind, kinds)
		}
	}

	d.app.tracer.follow = false
	d.explorerMenu.onChoose("tracer-follow")
	if !d.app.tracer.follow {
		t.Fatal("更多菜单未触发滚底原动作")
	}
	d.closeContextMenu()

	d.tracerToolbarAction(act("tracer-toolbar-more", "", 0))
	d.explorerMenu.onChoose("tracer-threshold2")
	if !d.explorerMenu.open {
		t.Fatal("更多菜单未打开耗时筛选")
	}
	d.closeContextMenu()

	d.tracerToolbarAction(act("tracer-toolbar-more", "", 0))
	d.explorerMenu.onChoose("tracer-slow-toggle")
	if !d.explorerMenu.open {
		t.Fatal("更多菜单未打开仅慢/错")
	}
	d.closeContextMenu()

	d.tracerToolbarAction(act("tracer-toolbar-more", "", 0))
	d.explorerMenu.onChoose("tracer-advanced")
	if !d.app.tracer.advancedOpen || !d.explorerMenu.open {
		t.Fatal("更多菜单未打开高级过滤")
	}
	d.closeContextMenu()
}

// TestTracerToolbarDetailMoreMenuActions 校验详情更多菜单可触发原动作。
func TestTracerToolbarDetailMoreMenuActions(t *testing.T) {
	d, dc, surface, physicalW := tracerToolbarTestWindow(t, 96, 360)
	defer surface.release()

	head := box(0, 0, physicalW, d.px(34))
	d.hits.reset()
	d.paintTracerDetailHeader(dc, head)
	if !d.tracerToolbarAction(act("tracer-detail-more", "", 0)) {
		t.Fatal("详情更多动作未处理")
	}
	if !d.explorerMenu.open {
		t.Fatal("详情更多菜单未打开")
	}
	kinds := tracerFilterMenuKinds(d)
	for _, kind := range []string{"tracer-copy-sql", "tracer-copy-sql-params", "tracer-sql-preview-toggle", "tracer-format", "tracer-open-sql", "tracer-explain"} {
		if _, ok := kinds[kind]; !ok {
			t.Fatalf("详情更多菜单缺少 %s: %v", kind, kinds)
		}
	}
	if !kinds["tracer-copy-sql-params"].disabled || !kinds["tracer-sql-preview-toggle"].disabled || kinds["tracer-explain"].disabled {
		t.Fatal("SQL Server 更多菜单的动作可用态不正确")
	}
	d.explorerMenu.onChoose("tracer-explain")
	if d.app.module != moduleSQL {
		t.Fatalf("详情更多菜单未触发执行计划/打开 SQL 原动作: module=%v", d.app.module)
	}
}
