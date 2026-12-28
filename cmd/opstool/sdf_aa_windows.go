package main

// sdf_aa_windows.go · 32-bit DIB 纯 Go SDF 抗锯齿原语（docs/UI_DESIGN_SPEC.md 第四节）。
//
// 圆角矩形、圆/状态点、斜线与弹出层弥散阴影只走这里的原语：边缘覆盖率由有符号
// 距离场解析计算，写入复用的 32-bit 预乘 DIB 后用 AlphaBlend 合成到目标 DC。
// 内部完全填满的区域直接用实心矩形绘制，只有圆角与描边边缘才逐像素计算覆盖率。
// 业务绘制层禁止直接调用锯齿原生 RoundRect / Ellipse；本文件是唯一豁免点，
// 且原生调用只在系统缺少 msimg32 AlphaBlend 时作为兜底。

import (
	"math"
	"sync"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

// 原生兜底（仅在 AlphaBlend 不可用时使用）。
var (
	sdfGdiRoundRect = gdi32.NewProc("RoundRect")
	sdfGdiEllipse   = gdi32.NewProc("Ellipse")
)

// Legacy DC-only calls still share the application's locked scratch space.
// New window-owned drawing paths use their own gfx.Raster.
var (
	sdfMu     sync.Mutex
	sdfRaster gfx.Raster
)

// releaseSDFScratch 释放复用的离屏表面与覆盖率缓存（主题切换 / 窗口销毁时调用）。
func releaseSDFScratch() {
	releaseShadowCache()
	sdfMu.Lock()
	defer sdfMu.Unlock()
	sdfRaster.Close()
	sdfMaskMu.Lock()
	clear(sdfMasks)
	sdfMaskMu.Unlock()
}

// ---- 覆盖率掩码缓存 ----

const sdfMaskCacheMax = 256

// sdfMaskKey 唯一确定一个覆盖率掩码。
type sdfMaskKey struct {
	kind       uint8
	w, h       int32
	a, b, c, d int32
}

const (
	sdfKindRoundRect uint8 = iota + 1
	sdfKindEllipse
)

var (
	sdfMaskMu sync.RWMutex
	sdfMasks  = map[sdfMaskKey][]uint8{}
)

func sdfCachedMask(key sdfMaskKey) ([]uint8, bool) {
	sdfMaskMu.RLock()
	defer sdfMaskMu.RUnlock()
	mask, ok := sdfMasks[key]
	return mask, ok
}

func sdfStoreMask(key sdfMaskKey, mask []uint8) {
	// Large path masks stay out of the bounded cache.
	if len(mask) > 16*1024 {
		return
	}
	sdfMaskMu.Lock()
	defer sdfMaskMu.Unlock()
	if len(sdfMasks) >= sdfMaskCacheMax {
		clear(sdfMasks)
	}
	sdfMasks[key] = mask
}

func sdfCoverage(dist float64) uint8 { return gfx.Coverage(dist) }

// ---- 合成 ----

func sdfBlendAvailable() bool { return blendIconDIB.Find() == nil }

// sdfComposite 把覆盖率掩码按 color 预乘后合成到目标 DC 的 (x, y)。
func sdfComposite(dc uintptr, x, y int32, mask []uint8, w, h int32, color uint32) {
	sdfCompositeGradient(dc, x, y, mask, w, h, color, color)
}

func sdfCompositeGradient(dc uintptr, x, y int32, mask []uint8, w, h int32, from, to uint32) {
	sdfMu.Lock()
	defer sdfMu.Unlock()
	sdfRaster.Composite(dc, gfx.Point{X: x, Y: y}, mask, w, h, gfx.Color(from), gfx.Color(to))
}

// sdfSolid 用 DC_BRUSH 填充实心矩形（内部区域不需要逐像素合成）。
func sdfSolid(dc uintptr, rect wapi.RECT, color uint32) {
	if rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return
	}
	brush, _, _ := getStockObject.Call(18) // DC_BRUSH
	previous, _, _ := procSelectObject.Call(dc, brush)
	setBrushColor.Call(dc, colorRef(color))
	fillClientRect.Call(dc, uintptr(unsafe.Pointer(&rect)), brush)
	procSelectObject.Call(dc, previous)
}

// ---- 原语 ----

// sdfCornerRadius 把请求的圆角钳到矩形的短边一半以内。
func sdfCornerRadius(rect wapi.RECT, radius int32) int32 {
	limit := min(rect.Right-rect.Left, rect.Bottom-rect.Top) / 2
	if radius > limit {
		radius = limit
	}
	if radius < 0 {
		radius = 0
	}
	return radius
}

// sdfCornerDist 返回像素中心到角区圆弧的有符号距离，并报告像素是否落在圆弧象限内。
// 象限外的边界由直边（实心矩形）负责，角区掩码只覆盖圆弧本身，避免在形状内部画出多余线条。
func sdfCornerDist(px, py, size, rad float64, cornerX, cornerY int32) (float64, bool) {
	cxArc, cyArc := rad, rad
	if cornerX > 0 {
		cxArc = size - rad
	}
	if cornerY > 0 {
		cyArc = size - rad
	}
	inX := (cornerX > 0 && px > cxArc) || (cornerX < 0 && px < cxArc)
	inY := (cornerY > 0 && py > cyArc) || (cornerY < 0 && py < cyArc)
	if !inX || !inY {
		return 0, false
	}
	return math.Hypot(px-cxArc, py-cyArc) - rad, true
}

// sdfCornerFillMask 生成 (2r+2)² 的角区填充掩码；cornerX/cornerY ∈ {-1,+1} 指向外角。
func sdfCornerFillMask(size, radius int32, cornerX, cornerY int32) []uint8 {
	key := sdfMaskKey{kind: sdfKindRoundRect, w: size, h: size, a: radius, b: cornerX, c: cornerY}
	if mask, ok := sdfCachedMask(key); ok {
		return mask
	}
	mask := make([]uint8, int(size)*int(size))
	for y := int32(0); y < size; y++ {
		row := y * size
		for x := int32(0); x < size; x++ {
			dist, inside := sdfCornerDist(float64(x)+0.5, float64(y)+0.5, float64(size), float64(radius), cornerX, cornerY)
			if !inside {
				continue
			}
			mask[row+x] = sdfCoverage(dist)
		}
	}
	sdfStoreMask(key, mask)
	return mask
}

// FillAARoundedRect 抗锯齿填充圆角矩形：像素列 [Left, Right) 完整覆盖，圆角处平滑过渡。
func FillAARoundedRect(dc uintptr, rect wapi.RECT, radius int32, color uint32) {
	w, h := rect.Right-rect.Left, rect.Bottom-rect.Top
	if dc == 0 || w <= 0 || h <= 0 {
		return
	}
	radius = sdfCornerRadius(rect, radius)
	if !sdfBlendAvailable() {
		sdfNativeRoundRect(dc, rect, radius, color, 0)
		return
	}
	if radius <= 0 {
		sdfSolid(dc, rect, color)
		return
	}
	// 实心十字（两条矩形完全落在形状内部）+ 四个角补丁。
	sdfSolid(dc, wapi.RECT{Left: rect.Left + radius, Top: rect.Top, Right: rect.Right - radius, Bottom: rect.Bottom}, color)
	sdfSolid(dc, wapi.RECT{Left: rect.Left, Top: rect.Top + radius, Right: rect.Left + radius, Bottom: rect.Bottom - radius}, color)
	sdfSolid(dc, wapi.RECT{Left: rect.Right - radius, Top: rect.Top + radius, Right: rect.Right, Bottom: rect.Bottom - radius}, color)
	size := 2*radius + 2
	for _, corner := range [4][2]int32{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
		mask := sdfCornerFillMask(size, radius, corner[0], corner[1])
		originX := rect.Left
		if corner[0] > 0 {
			originX = rect.Right - size
		}
		originY := rect.Top
		if corner[1] > 0 {
			originY = rect.Bottom - size
		}
		sdfComposite(dc, originX, originY, mask, size, size, color)
	}
}

// sdfCornerStrokeMask 生成 (2r+2)² 的角区描边掩码；只画圆弧段，描边内对齐。
func sdfCornerStrokeMask(size, radius, width int32, cornerX, cornerY int32) []uint8 {
	key := sdfMaskKey{kind: sdfKindRoundRect, w: size, h: size, a: radius, b: cornerX, c: cornerY, d: width}
	if mask, ok := sdfCachedMask(key); ok {
		return mask
	}
	mask := make([]uint8, int(size)*int(size))
	half := float64(width) / 2
	for y := int32(0); y < size; y++ {
		row := y * size
		for x := int32(0); x < size; x++ {
			dist, inside := sdfCornerDist(float64(x)+0.5, float64(y)+0.5, float64(size), float64(radius), cornerX, cornerY)
			if !inside {
				continue
			}
			mask[row+x] = sdfCoverage(math.Abs(dist+half) - half)
		}
	}
	sdfStoreMask(key, mask)
	return mask
}

// StrokeAARoundedRect 抗锯齿描边圆角矩形；描边内对齐，1px 描边落在整像素上。
func StrokeAARoundedRect(dc uintptr, rect wapi.RECT, radius int32, color uint32, width int32) {
	if width <= 0 {
		width = 1
	}
	w, h := rect.Right-rect.Left, rect.Bottom-rect.Top
	if dc == 0 || w <= 0 || h <= 0 {
		return
	}
	radius = sdfCornerRadius(rect, radius)
	if !sdfBlendAvailable() {
		sdfNativeRoundRect(dc, rect, radius, color, width)
		return
	}
	if 2*width > min(w, h) {
		FillAARoundedRect(dc, rect, radius, color)
		return
	}
	// 四条直边（实心矩形）+ 四个圆角弧补丁。
	sdfSolid(dc, wapi.RECT{Left: rect.Left + radius, Top: rect.Top, Right: rect.Right - radius, Bottom: rect.Top + width}, color)
	sdfSolid(dc, wapi.RECT{Left: rect.Left + radius, Top: rect.Bottom - width, Right: rect.Right - radius, Bottom: rect.Bottom}, color)
	sdfSolid(dc, wapi.RECT{Left: rect.Left, Top: rect.Top + radius, Right: rect.Left + width, Bottom: rect.Bottom - radius}, color)
	sdfSolid(dc, wapi.RECT{Left: rect.Right - width, Top: rect.Top + radius, Right: rect.Right, Bottom: rect.Bottom - radius}, color)
	if radius <= 0 {
		return
	}
	size := 2*radius + 2
	for _, corner := range [4][2]int32{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
		mask := sdfCornerStrokeMask(size, radius, width, corner[0], corner[1])
		originX := rect.Left
		if corner[0] > 0 {
			originX = rect.Right - size
		}
		originY := rect.Top
		if corner[1] > 0 {
			originY = rect.Bottom - size
		}
		sdfComposite(dc, originX, originY, mask, size, size, color)
	}
}

// FillAACircle 抗锯齿填充实心圆（状态点、圆点）。
func FillAACircle(dc uintptr, cx, cy, r int32, color uint32) {
	if dc == 0 || r <= 0 {
		return
	}
	if !sdfBlendAvailable() {
		sdfNativeEllipse(dc, cx, cy, r, r, color, 0)
		return
	}
	sdfMu.Lock()
	defer sdfMu.Unlock()
	sdfRaster.Circle(dc, gfx.Point{X: cx, Y: cy}, r, gfx.Color(color), 0)
}

// StrokeAACircle 抗锯齿描边圆（时钟、放大镜外圈）。
func StrokeAACircle(dc uintptr, cx, cy, r int32, color uint32, width float32) {
	if dc == 0 || r <= 0 {
		return
	}
	if width <= 0 {
		width = 1
	}
	if !sdfBlendAvailable() {
		sdfNativeEllipse(dc, cx, cy, r, r, color, int32(math.Round(float64(width))))
		return
	}
	sdfMu.Lock()
	defer sdfMu.Unlock()
	sdfRaster.Circle(dc, gfx.Point{X: cx, Y: cy}, r, gfx.Color(color), width)
}

// strokeAAEllipse 抗锯齿描边椭圆（图标中的椭圆轮廓）。
func strokeAAEllipse(dc uintptr, cx, cy, rx, ry int32, color uint32, width int32) {
	if dc == 0 || rx <= 0 || ry <= 0 {
		return
	}
	if width <= 0 {
		width = 1
	}
	if !sdfBlendAvailable() {
		sdfNativeEllipse(dc, cx, cy, rx, ry, color, width)
		return
	}
	key := sdfMaskKey{kind: sdfKindEllipse, a: rx, b: ry, d: width}
	pad := (width+1)/2 + 1
	w, h := 2*(rx+pad), 2*(ry+pad)
	key.w, key.h = w, h
	mask, ok := sdfCachedMask(key)
	if !ok {
		mask = make([]uint8, int(w)*int(h))
		scale := float64(min(rx, ry))
		half := float64(width) / 2
		centerX, centerY := float64(cx), float64(cy)
		for y := int32(0); y < h; y++ {
			ny := (float64(cy-ry-pad+y) + 0.5 - centerY) / float64(ry)
			row := y * w
			for x := int32(0); x < w; x++ {
				nx := (float64(cx-rx-pad+x) + 0.5 - centerX) / float64(rx)
				dist := math.Abs((math.Hypot(nx, ny)-1)*scale) - half
				mask[row+x] = sdfCoverage(dist)
			}
		}
		sdfStoreMask(key, mask)
	}
	sdfComposite(dc, cx-rx-pad, cy-ry-pad, mask, w, h, color)
}

// DrawAALine 抗锯齿直线（圆头线帽）。
func DrawAALine(dc uintptr, x1, y1, x2, y2 int32, color uint32, width float32) {
	if dc == 0 {
		return
	}
	if width <= 0 {
		width = 1
	}
	if !sdfBlendAvailable() {
		sdfNativeLine(dc, x1, y1, x2, y2, color, int32(math.Round(float64(width))))
		return
	}
	sdfMu.Lock()
	defer sdfMu.Unlock()
	sdfRaster.Line(dc, gfx.Point{X: x1, Y: y1}, gfx.Point{X: x2, Y: y2}, gfx.Color(color), width)
}

func sdfRoundedRectDistance(r wapi.RECT, x, y float64, radius int32) float64 {
	return gfx.RoundedRectDistance(gfx.Rect(r), x, y, radius)
}

func fillSDFRoundedGradient(dc uintptr, r wapi.RECT, radius int32, from, to uint32) {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if dc == 0 || w <= 0 || h <= 0 {
		return
	}
	if !sdfBlendAvailable() || from == to {
		FillAARoundedRect(dc, r, radius, from)
		return
	}
	radius = sdfCornerRadius(r, radius)
	if radius == 0 {
		for y := r.Top; y < r.Bottom; y++ {
			color := blendColor(from, to, float64(y-r.Top)/float64(max(1, h-1)))
			sdfSolid(dc, box(r.Left, y, w, 1), color)
		}
		return
	}
	key := sdfMaskKey{kind: sdfKindRoundRect, w: w, h: h, a: radius}
	mask, ok := sdfCachedMask(key)
	if !ok {
		mask = make([]uint8, int(w)*int(h))
		local := box(0, 0, w, h)
		for y := range h {
			for x := range w {
				mask[y*w+x] = sdfCoverage(sdfRoundedRectDistance(local, float64(x)+0.5, float64(y)+0.5, radius))
			}
		}
		sdfStoreMask(key, mask)
	}
	sdfCompositeGradient(dc, r.Left, r.Top, mask, w, h, from, to)
}

// DrawSoftShadow 在 32-bit PARGB 缓冲上绘制卡片外扩弥散阴影，保留卡片内部。
func DrawSoftShadow(pixels []uint32, w, h int32, card wapi.RECT, radius, dpi int32, dark bool) {
	if w <= 0 || h <= 0 || len(pixels) < int(w)*int(h) || blockedRect(card) {
		return
	}
	// 只缓存卡片及模糊边缘，外围的纯色遮罩直接写入目标 DIB。
	pad := shadowPadding(dpi)
	left, top := max(0, card.Left-pad), max(0, card.Top-pad)
	right, bottom := min(w, card.Right+pad), min(h, card.Bottom+pad)
	palette := shadowPalette(dark)
	base := palette[0]
	var tile []uint8
	if right > left && bottom > top {
		local := box(card.Left-left, card.Top-top, card.Right-card.Left, card.Bottom-card.Top)
		tile = settingsShadowOverlay(local, right-left, bottom-top, radius, dpi, dark)
	}
	for y := int32(0); y < h; y++ {
		row := pixels[y*w : (y+1)*w]
		if tile == nil || y < top || y >= bottom {
			for x := range row {
				row[x] = base
			}
			continue
		}
		for x := range row[:left] {
			row[x] = base
		}
		for x := right; x < w; x++ {
			row[x] = base
		}
		start := (y - top) * (right - left)
		for x, v := range tile[start : start+right-left] {
			if v != 255 {
				row[int(left)+x] = palette[v]
			}
		}
	}
}

// ---- 原生兜底（仅在 AlphaBlend 不可用时使用） ----

func sdfNativeRoundRect(dc uintptr, rect wapi.RECT, radius int32, color uint32, stroke int32) {
	pen, _, _ := gdiCreatePen.Call(0, uintptr(max(1, stroke)), colorRef(color))
	previous, _, _ := procSelectObject.Call(dc, pen)
	brush, _, _ := getStockObject.Call(5) // NULL_BRUSH
	if stroke == 0 {
		brush, _, _ = getStockObject.Call(18) // DC_BRUSH
	}
	brushPrevious, _, _ := procSelectObject.Call(dc, brush)
	if stroke == 0 {
		setBrushColor.Call(dc, colorRef(color))
	}
	sdfGdiRoundRect.Call(dc, uintptr(rect.Left), uintptr(rect.Top), uintptr(rect.Right), uintptr(rect.Bottom),
		uintptr(radius*2), uintptr(radius*2))
	procSelectObject.Call(dc, brushPrevious)
	procSelectObject.Call(dc, previous)
	if pen != 0 {
		procDeleteObject.Call(pen)
	}
}

func sdfNativeEllipse(dc uintptr, cx, cy, rx, ry int32, color uint32, stroke int32) {
	pen, _, _ := gdiCreatePen.Call(0, uintptr(max(1, stroke)), colorRef(color))
	previous, _, _ := procSelectObject.Call(dc, pen)
	brush, _, _ := getStockObject.Call(5)
	if stroke == 0 {
		brush, _, _ = getStockObject.Call(18)
	}
	brushPrevious, _, _ := procSelectObject.Call(dc, brush)
	if stroke == 0 {
		setBrushColor.Call(dc, colorRef(color))
	}
	sdfGdiEllipse.Call(dc, uintptr(cx-rx), uintptr(cy-ry), uintptr(cx+rx), uintptr(cy+ry))
	procSelectObject.Call(dc, brushPrevious)
	procSelectObject.Call(dc, previous)
	if pen != 0 {
		procDeleteObject.Call(pen)
	}
}

func sdfNativeLine(dc uintptr, x1, y1, x2, y2 int32, color uint32, stroke int32) {
	pen, _, _ := gdiCreatePen.Call(0, uintptr(max(1, stroke)), colorRef(color))
	previous, _, _ := procSelectObject.Call(dc, pen)
	moveTo.Call(dc, uintptr(x1), uintptr(y1), 0)
	lineTo.Call(dc, uintptr(x2), uintptr(y2))
	procSelectObject.Call(dc, previous)
	if pen != 0 {
		procDeleteObject.Call(pen)
	}
}
