package main

// V706 · G471–G500 追踪/审计长列表与详情稳定性回归（R06 采纳）。

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func v7TA() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleTrace
	return d
}

func v7Seed500(d *nativeWindow) {
	d.app.history = nil
	for i := 0; i < 500; i++ {
		mod := "SQL"
		title := fmt.Sprintf("脚本-%03d.sql", i)
		if i%50 == 0 {
			title = "同名.sql" // 同名记录
		}
		if i%25 == 0 {
			mod = "未知模块" // 旧格式/未知模块兼容
		}
		d.app.history = append(d.app.history, historyEntry{
			time: "15:00", title: title, target: fmt.Sprintf("目标-%03d", i%37),
			module: mod, status: statusDone, elapsed: time.Duration(i) * time.Millisecond,
			rows: i,
		})
	}
}

// TestV706G473G474FiveHundred：500 条跨模块/同名记录绘制与绘制期选择。
func TestV706G473G474FiveHundred(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	v7Seed500(d)
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	if len(nightHits(d)["trace-row"]) == 0 {
		t.Fatal("无行命中")
	}
	// 绘制期选择：traceRowOpen 基于当前帧 paintedRows。
	before := d.app.trace.paintedRows[0]
	d.traceRowOpen(before)
	if !d.app.trace.detailOpen || d.app.trace.detail.title != before.title {
		t.Fatal("绘制期选择失败")
	}
}

// TestV706G476PrependKeepsDetail：新事件前插保持详情（帧快照+结构相等）。
func TestV706G476PrependKeepsDetail(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = v6TARows()
	rows := d.traceRows()
	d.traceRowOpen(rows[2])
	d.app.history = append([]historyEntry{{time: "16:00", title: "最新.sql", module: "SQL", status: statusDone}}, d.app.history...)
	d.paintTrace(0, v5WorkArea(1000, 720))
	if !d.app.trace.detailOpen || d.app.trace.detail.title != rows[2].title {
		t.Fatal("前插串行")
	}
}

// TestV706G481G482CapacityAndDPI：容量来自实际区域；DPI 变化页码收敛不越界。
func TestV706G481G482CapacityAndDPI(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	v7Seed500(d)
	for _, dpi := range []int32{96, 120, 144, 96} {
		d.dpi = dpi
		d.painter = newNativePainter(d.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		defer p17ReleaseWindowGDI(d, d.painter)
		d.hits.reset()
		d.paintTrace(0, v5WorkArea(1000, 720))
		rows := len(d.traceRows())
		pages := (rows + d.app.trace.lastCap - 1) / d.app.trace.lastCap
		if d.app.trace.page >= pages {
			t.Fatalf("dpi=%d 页越界 page=%d pages=%d", dpi, d.app.trace.page, pages)
		}
	}
}

// TestV706G484NarrowDetailHidesHits：窄窗详情覆盖列表时移除隐藏命中。
func TestV706G484NarrowDetailHidesHits(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = v6TARows()
	rows := d.traceRows()
	d.traceRowOpen(rows[0])
	area := v5WorkArea(800, 600) // 窄窗：详情遮住列表
	d.hits.reset()
	d.paintTrace(0, area)
	for _, h := range d.hits.regions {
		if h.action.kind == "trace-row" {
			t.Fatal("被覆盖的行仍登记命中")
		}
	}
}

// TestV706G486FilterReset：筛选指纹变更 → 页码归零；同筛选翻页保持。
func TestV706G486FilterReset(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	v7Seed500(d)
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	d.tracePageShift(2)
	pageBefore := d.app.trace.page
	d.hits.reset()
	d.paintTrace(0, area) // 同筛选再绘：页保持
	if d.app.trace.page != pageBefore {
		t.Fatal("同筛选页被重置")
	}
	// 变更门槛 → 归零。
	d.app.trace.threshold = 500
	d.hits.reset()
	d.paintTrace(0, area)
	if d.app.trace.page != 0 {
		t.Fatalf("门槛变更未归零 %d", d.app.trace.page)
	}
	// 审计模块筛选同理。
	d.app.module = moduleAudit
	d.app.audit.page = 3
	d.app.audit.moduleFilter = "SQL"
	d.hits.reset()
	d.paintAudit(0, area)
	if d.app.audit.page != 0 {
		t.Fatalf("模块筛选未归零 %d", d.app.audit.page)
	}
}

// TestV606G491UnknownModuleCompat：旧记录未知模块在审计可检索、无崩溃。
func TestV606G491UnknownModuleCompat(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	v7Seed500(d)
	d.app.module = moduleAudit
	d.app.audit.moduleFilter = "全部"
	d.app.audit.search = "脚本-003"
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAudit(0, area)
	if len(nightHits(d)["histrow"]) == 0 {
		t.Fatal("未知模块旧记录不可检索")
	}
}

// TestV606G494PrependStress：前插压力下按键与鼠标定位同一记录。
func TestV606G494PrependStress(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = v6TARows()
	area := v5WorkArea(1000, 720)
	d.paintTrace(0, area)
	rows := d.traceRows()
	d.traceRowOpen(rows[1])
	for i := 0; i < 50; i++ {
		d.app.history = append([]historyEntry{{time: "16:0" + string(rune('0'+i%10)), title: fmt.Sprintf("前插-%02d", i), module: "SQL", status: statusDone}}, d.app.history...)
	}
	d.paintTrace(0, area)
	if !d.app.trace.detailOpen || d.app.trace.detail.title != rows[1].title {
		t.Fatal("前插压力串行")
	}
}

// TestV606G488G489DefaultsAndClip：零值/缺省区分与长字段裁切（绘制路径）。
func TestV606G488G489DefaultsAndClip(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = []historyEntry{
		{title: "零行", module: "SQL", status: statusDone, elapsed: 0, rows: 0},
		{title: strings.Repeat("长目标", 40), target: strings.Repeat("t.", 60), module: "SQL", status: statusFailed, elapsed: 5 * time.Millisecond},
	}
	d.traceRowOpen(d.app.history[0])
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	func() {
		defer func() {
			if err := recover(); err != nil {
				t.Fatalf("缺省/裁切绘制 panic: %v", err)
			}
		}()
		d.paintTrace(0, area)
	}()
	// 长目标记录详情（裁切矩形内绘制）。
	d.traceRowOpen(d.app.history[1])
	d.hits.reset()
	d.paintTrace(0, area)
}

// TestV606G490SyntheticSecretBoundary：合成秘密不进入追踪详情投影。
func TestV606G490SyntheticSecretBoundary(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = []historyEntry{{
		time: "15:00", title: "含秘密标题 sk-synthetic-123", target: "t", module: "SQL",
		status: statusDone, detail: "SELECT * FROM k WHERE token='sk-synthetic-123'",
	}}
	d.traceRowOpen(d.app.history[0])
	// 投影显示标题原样（标题非凭据），但语句正文不进入任何绘制（G328 结构保证）。
	src, err := os.ReadFile("ui_v6_modules_trace_audit_windows.go")
	if err != nil {
		t.Skip("源码不可读")
	}
	if strings.Contains(string(src), "row(\"语句\"") || strings.Contains(string(src), `paintText(h.detail)`) {
		t.Fatal("追踪详情展示语句正文")
	}
}
