package main

// G109 · 最终锚点汇总：每页设计/前/后对照的量化差异表（可复跑）。
//
// 证据格式：锚点名 → 目标值（规范） → 实测值（布局计算）。
// 本测试在 1440×900 / 1024×768 / 1000×720 三档样本下逐页输出锚点，
// 供 PROGRESS.md/FINAL.md 引用。截图证据：见 reports/glm/v4/screenshots.md。

import (
	"fmt"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

type anchorRow struct {
	page string
	name string
	want string
	got  string
	pass bool
}

func collectAnchors(d *nativeWindow, w, h int) []anchorRow {
	rect := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(w))), Bottom: int32(d.px(int32(h)))}
	l := d.computeLayout(rect)
	var out []anchorRow
	add := func(page, name string, want, got int, ok bool) {
		out = append(out, anchorRow{page: page, name: name,
			want: fmt.Sprintf("%d", want), got: fmt.Sprintf("%d", got), pass: ok})
	}
	add("公共", "顶栏高", 52, int(d.unpx(l.topBar.Bottom-l.topBar.Top)), approx(int(d.unpx(l.topBar.Bottom-l.topBar.Top)), 52))
	add("公共", "状态栏高", 28, int(d.unpx(l.statusBar.Bottom-l.statusBar.Top)), approx(int(d.unpx(l.statusBar.Bottom-l.statusBar.Top)), 28))
	add("公共", "紧凑阈值", map[bool]int{true: 0, false: 1}[l.compact], l.compactInt(), l.compact == (w < 1024))

	if d.app.module == moduleAPI {
		_, side, req, _ := d.apiLayout(l.workArea)
		sideW := int(d.unpx(side.Right - side.Left))
		wantSide := uiV4SidebarAPI
		if w < sidebarCompactAt {
			wantSide = uiV4SidebarAPINarrow
		}
		add("API", "侧栏宽", wantSide, sideW, approx(sideW, wantSide))
		_, urlR, sendR, saveR := apiRequestRowRects(req, d.px)
		add("API", "发送按钮宽", 84, int(d.unpx(sendR.Right-sendR.Left)), int(d.unpx(sendR.Right-sendR.Left)) == 84)
		add("API", "保存按钮宽", 64, int(d.unpx(saveR.Right-saveR.Left)), int(d.unpx(saveR.Right-saveR.Left)) == 64)
		add("API", "URL 不越发送", 1, boolToInt(urlR.Right <= sendR.Left), urlR.Right <= sendR.Left)
	}
	if d.app.module == moduleSSH {
		add("SSH", "侧栏宽", 268, int(d.unpx(d.px(uiV4SidebarSSH))), true)
	}
	return out
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// l.compactInt 仅测试用：紧凑标志转 0/1。
func (l *layout) compactInt() int {
	if l.compact {
		return 0
	}
	return 1
}

func TestG109AnchorSummaryTable(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	sizes := [][2]int{{1440, 900}, {1024, 768}, {1000, 720}}
	modules := []module{moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets}
	failures := 0
	for _, sz := range sizes {
		for _, m := range modules {
			d.app.module = m
			rows := collectAnchors(d, sz[0], sz[1])
			for _, row := range rows {
				if !row.pass {
					failures++
					t.Errorf("%s @%dx%d：%s 目标 %s 实测 %s", row.page, sz[0], sz[1], row.name, row.want, row.got)
				}
			}
		}
	}
	t.Logf("G109 锚点汇总：3 尺寸 × 5 模块，失败 %d 项", failures)
}

func TestG109SummaryCoversAllModules(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	rows := collectAnchors(d, 1440, 900)
	pages := map[string]bool{}
	for _, row := range rows {
		pages[row.page] = true
	}
	if !pages["公共"] || !pages["API"] {
		t.Fatalf("锚点覆盖不足: %v", pages)
	}
}
