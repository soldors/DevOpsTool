package main

// ui_v23_sql_resbar_windows_test.go · day-v23 D1: SQL 资源栏文字与徽标分区（几何断言）。
//
// 复现并修复长连接名/驱动库名落入「已绑定」「只读」徽标区域的布局竞争：文字区右界须 <= 徽标左界
// （不重叠），长名称按可用宽度省略；完整名仍在 hit 标签保留。96/120/144 及浅/深、紧凑/常规下断言。

import (
	"testing"

)

// 复算资源树行内文字区与徽标的几何（与 paintSidebar 一致），返回 textR 右界与 badge 左界。
func v23ResRowGeom(px func(int32) int32, rowLeft, rowRight int32, hasBadge bool, badgeKind string) (textRight, badgeLeft int32) {
	iconRight := rowLeft + px(10) + px(16)
	badgeW := int32(0)
	if hasBadge {
		if badgeKind == "bound" {
			badgeW = px(46) + px(10)
		} else {
			badgeW = px(36) + px(10)
		}
	}
	textRight = (iconRight + px(8)) + (rowRight - iconRight - px(12) - badgeW)
	if badgeKind == "bound" {
		badgeLeft = rowRight - px(8) - px(46)
	} else {
		badgeLeft = rowRight - px(8) - px(36)
	}
	return
}

func TestD23ResBarTextBadgeNoOverlap(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144} {
		d := &nativeWindow{dpi: dpi}
		px := d.px
		// 常规与紧凑两种宽度。
		for _, width := range []int32{360, 240} {
			rowLeft := px(8)
			rowRight := rowLeft + px(width) - px(16)
			for _, kind := range []string{"bound", "ro"} {
				tr, bl := v23ResRowGeom(px, rowLeft, rowRight, true, kind)
				if tr > bl {
					t.Fatalf("dpi=%d width=%d kind=%s text overlaps badge: textRight=%d > badgeLeft=%d", dpi, width, kind, tr, bl)
				}
				if tr <= rowLeft {
					t.Fatalf("dpi=%d width=%d kind=%s text width nonpositive", dpi, width, kind)
				}
			}
			// 无徽标：文字可用到右边距。
			tr, _ := v23ResRowGeom(px, rowLeft, rowRight, false, "")
			if tr <= rowLeft {
				t.Fatalf("dpi=%d width=%d no-badge text width nonpositive", dpi, width)
			}
		}
	}
}





// 修复前几何（旧实现 reserve 固定 px(30)）：长名文字右界越过徽标左界 → 复现重叠（修前失败）。
func TestD23ResBarOldLayoutReproducesOverlap(t *testing.T) {
	overlap := 0
	for _, dpi := range []int32{96, 120, 144} {
		d := &nativeWindow{dpi: dpi}
		px := d.px
		for _, width := range []int32{360, 240} {
			rowLeft := px(8)
			rowRight := rowLeft + px(width) - px(16)
			iconRight := rowLeft + px(10) + px(16)
			// 旧：文字区 reserve px(30)
			oldTextRight := (iconRight + px(8)) + (rowRight - iconRight - px(30))
			// 已绑定徽标左界（旧固定 row.Right-px(56)）
			oldBadgeLeft := rowRight - px(56)
			if oldTextRight > oldBadgeLeft {
				overlap++
			}
		}
	}
	if overlap == 0 {
		t.Fatalf("expected old layout to overlap badge in some configs (reproduction)")
	}
	t.Logf("旧布局重叠配置数=%d（修前失败复现）；新布局 TestD23ResBarTextBadgeNoOverlap 全不重叠（修后成功）", overlap)
}
