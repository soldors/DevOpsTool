package main

// 关键图标同源绘制（ui-detail-refinement 图标落实）。
//
// 统一以 24×24 设计网格为母版，基准描边 1.75；给定目标矩形与 DPI，按比例把网格坐标
// 映射到物理像素，并使描边宽度随尺寸缩放（16 逻辑图标在 100/125/150% 下为 16/20/24
// 物理像素）。圆形/斜线/转角按实际像素校对。绘制与命中区域分别定义（调用处登记 hits）。

import (
	"math"

	"github.com/twgh/xcgui/wapi"
)

// iconScale 提供 24 网格到目标矩形的一次换算。
type iconScale struct {
	r    wapi.RECT
	size int32 // 目标边长（物理像素）
	dpi  int32
}

type iconPenKey struct {
	width int32
	color uint32
}

func newIcon(p nativePainter, r wapi.RECT) iconScale {
	// 取矩形较短边为正方形边长，居中。
	w := r.Right - r.Left
	h := r.Bottom - r.Top
	s := w
	if h < s {
		s = h
	}
	// 居中正方形。
	cx := r.Left + w/2
	cy := r.Top + h/2
	sq := wapi.RECT{Left: cx - s/2, Top: cy - s/2, Right: cx - s/2 + s, Bottom: cy - s/2 + s}
	return iconScale{r: sq, size: s, dpi: gDPI}
}

// x/y 把 24 网格坐标换算到像素。
func (i iconScale) x(g float64) int32 { return i.r.Left + int32(g/24*float64(i.size)) }
func (i iconScale) y(g float64) int32 { return i.r.Top + int32(g/24*float64(i.size)) }

// pen 返回随尺寸缩放的描边数（1.75/24 * size，四舍五入，至少 1）。
func (i iconScale) pen() int32 {
	w := int32(1.75/24*float64(i.size) + 0.5)
	if w < 1 {
		w = 1
	}
	return w
}

// line scales both the coordinates and the stroke using the same icon grid.
func (i iconScale) line(dc uintptr, p nativePainter, x1, y1, x2, y2 float64, color uint32) {
	width := i.pen()
	if width == 1 || p.iconPens == nil {
		p.stroke(dc, i.x(x1), i.y(y1), i.x(x2), i.y(y2), color)
		return
	}
	key := iconPenKey{width, color}
	pen := p.iconPens[key]
	if pen == 0 {
		pen, _, _ = gdiCreatePen.Call(0, uintptr(width), colorRef(color))
		if pen == 0 {
			p.stroke(dc, i.x(x1), i.y(y1), i.x(x2), i.y(y2), color)
			return
		}
		p.iconPens[key] = pen
	}
	prev, _, _ := selectObject.Call(dc, pen)
	moveTo.Call(dc, uintptr(i.x(x1)), uintptr(i.y(y1)), 0)
	lineTo.Call(dc, uintptr(i.x(x2)), uintptr(i.y(y2)))
	selectObject.Call(dc, prev)
}

// rect 画缩放后的矩形边框（网格坐标）。
func (i iconScale) rect(dc uintptr, p nativePainter, x1, y1, x2, y2 float64, color uint32) {
	p.roundFrame(dc, wapi.RECT{Left: i.x(x1), Top: i.y(y1), Right: i.x(x2), Bottom: i.y(y2)}, 1, color, i.pen())
}

// ---- 具体图标（24 网格母版） ----

// iconSettings：齿轮（八齿环 + 中心孔），区别于旧的小圆点。
func iconSettings(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	cx, cy := 12.0, 12.0
	// 外齿：8 段短径线。
	outer, inner := 10.0, 7.0
	for k := 0; k < 8; k++ {
		ang := float64(k) * 3.14159265 / 4
		x1 := cx + outer*cosf(ang)
		y1 := cy + outer*sinf(ang)
		x2 := cx + inner*cosf(ang)
		y2 := cy + inner*sinf(ang)
		i.line(dc, p, x1, y1, x2, y2, color)
	}
	// 环。
	i.rect(dc, p, 7, 7, 17, 17, color)
	// 中心孔。
	p.roundFrame(dc, wapi.RECT{Left: i.x(10), Top: i.y(10), Right: i.x(14), Bottom: i.y(14)}, int32(2.0/24*float64(i.size)), color, i.pen())
}

// iconDatabase：堆叠圆柱。
func iconDatabase(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	// 顶盖椭圆（用两条弧近似：矩形顶部圆角 + 上缘）。
	p.roundFrame(dc, wapi.RECT{Left: i.x(5), Top: i.y(4), Right: i.x(19), Bottom: i.y(9)}, int32(3.0/24*float64(i.size)), color, i.pen())
	// 两条“层”分隔线。
	i.line(dc, p, 5, 12, 19, 12, color)
	i.line(dc, p, 5, 16, 19, 16, color)
	// 左右侧壁。
	i.line(dc, p, 5, 6, 5, 19, color)
	i.line(dc, p, 19, 6, 19, 19, color)
	// 底弧。
	i.line(dc, p, 5, 19, 19, 19, color)
}

// iconTable：表格（外框 + 表头横线 + 中竖线）。
func iconTable(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.rect(dc, p, 4, 5, 20, 19, color)
	i.line(dc, p, 4, 9, 20, 9, color)
	i.line(dc, p, 12, 9, 12, 19, color)
}

// iconFile：文件（折角轮廓 + 两行文本线）。
func iconFile(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.rect(dc, p, 6, 3, 18, 21, color)
	i.line(dc, p, 9, 11, 15, 11, color)
	i.line(dc, p, 9, 15, 15, 15, color)
}

// iconPlay：运行实心三角。
func iconPlay(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	pts := []wapi.POINT{
		{X: i.x(7), Y: i.y(4)},
		{X: i.x(19), Y: i.y(12)},
		{X: i.x(7), Y: i.y(20)},
	}
	p.poly(dc, color, pts)
}

// iconStop：停止方框（实心）。
func iconStop(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	p.fillRect(dc, wapi.RECT{Left: i.x(6), Top: i.y(6), Right: i.x(18), Bottom: i.y(18)}, color)
}

// iconSort：单独绘制的排序箭头（上/下），不再拼进字符串。
func iconSort(dc uintptr, p nativePainter, r wapi.RECT, asc bool, color uint32) {
	i := newIcon(p, r)
	cx := 12.0
	if asc {
		i.line(dc, p, cx-4, 15, cx, 9, color)
		i.line(dc, p, cx, 9, cx+4, 15, color)
	} else {
		i.line(dc, p, cx-4, 9, cx, 15, color)
		i.line(dc, p, cx, 15, cx+4, 9, color)
	}
}

// iconExport：导出（下箭头入托盘）。
func iconExport(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.line(dc, p, 12, 4, 12, 15, color)
	i.line(dc, p, 7, 10, 12, 15, color)
	i.line(dc, p, 17, 10, 12, 15, color)
	i.line(dc, p, 5, 19, 19, 19, color)
}

// iconDetail：详情（分栏图形）。
func iconDetail(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.rect(dc, p, 4, 5, 20, 19, color)
	i.line(dc, p, 14, 5, 14, 19, color)
}

// 三角函数包装（避免额外导入 math 到多处）。
func cosf(a float64) float64 { return math.Cos(a) }
func sinf(a float64) float64 { return math.Sin(a) }
