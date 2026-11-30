package main

// sql_explorer_v4_icons_windows.go · 对象浏览器 v4 的 GDI+ 矢量图标。
//
// 全部图标用 GDI+ 路径绘制（SmoothingModeAntiAlias），不依赖字体字符，
// 避免 ▸ / ▾ / ★ 等 Unicode 字形在不同字体下宽度与锯齿不一致。

import (
	"math"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

// aaLine 绘制抗锯齿直线（1.5 逻辑像素笔宽）。
func aaLine(dc uintptr, x1, y1, x2, y2 int32, color uint32, width float32) {
	g, release := aaGraphics(dc)
	if g == 0 {
		return
	}
	defer release()
	var pen uintptr
	if ok, _, _ := gdipCreatePen1.Call(uintptr(argb(color)), uintptrOfFloat(width), 2, uintptrOfPtr(&pen)); ok != 0 || pen == 0 {
		return
	}
	defer gdipDeletePen.Call(pen)
	gdipDrawLine.Call(g, pen, uintptrOfFloat(float32(x1)+0.5), uintptrOfFloat(float32(y1)+0.5),
		uintptrOfFloat(float32(x2)+0.5), uintptrOfFloat(float32(y2)+0.5))
}

// aaCircleFill 绘制实心圆（状态灯）。
func aaCircleFill(dc uintptr, cx, cy, r int32, color uint32) {
	g, release := aaGraphics(dc)
	if g == 0 {
		return
	}
	defer release()
	var brush uintptr
	if ok, _, _ := gdipCreateSolidFill.Call(uintptr(argb(color)), uintptrOfPtr(&brush)); ok != 0 || brush == 0 {
		return
	}
	defer gdipDeleteBrush.Call(brush)
	path := aaCirclePath(cx, cy, r)
	if path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	gdipFillPath.Call(g, brush, path)
}

// aaCircleStroke 绘制空心圆（时钟/放大镜外圈）。
func aaCircleStroke(dc uintptr, cx, cy, r int32, color uint32, width float32) {
	g, release := aaGraphics(dc)
	if g == 0 {
		return
	}
	defer release()
	var pen uintptr
	if ok, _, _ := gdipCreatePen1.Call(uintptr(argb(color)), uintptrOfFloat(width), 2, uintptrOfPtr(&pen)); ok != 0 || pen == 0 {
		return
	}
	defer gdipDeletePen.Call(pen)
	path := aaCirclePath(cx, cy, r)
	if path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	gdipDrawPath.Call(g, pen, path)
}

// aaCirclePath 构造圆形路径（四段 90° 弧）。
func aaCirclePath(cx, cy, r int32) uintptr {
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return 0
	}
	d := float32(r) * 2
	x, y := float32(cx-r), float32(cy-r)
	// 圆：四段 90° 弧共用同一个外接矩形（不是圆角矩形的四个角盒）。
	starts := [][2]float32{{180, 90}, {270, 90}, {0, 90}, {90, 90}}
	for _, st := range starts {
		gdipAddPathArc.Call(path, uintptrOfFloat(x), uintptrOfFloat(y), uintptrOfFloat(d),
			uintptrOfFloat(d), uintptrOfFloat(st[0]), uintptrOfFloat(st[1]))
	}
	gdipClosePathFigure.Call(path)
	return path
}

// aaPolyline 按点序列画折线（箭头、星标、网格）。
func aaPolyline(dc uintptr, pts []wapi.POINT, color uint32, width float32, close bool) {
	if len(pts) < 2 {
		return
	}
	g, release := aaGraphics(dc)
	if g == 0 {
		return
	}
	defer release()
	var pen uintptr
	if ok, _, _ := gdipCreatePen1.Call(uintptr(argb(color)), uintptrOfFloat(width), 2, uintptrOfPtr(&pen)); ok != 0 || pen == 0 {
		return
	}
	defer gdipDeletePen.Call(pen)
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	gdipAddPathLine.Call(path, uintptrOfFloat(float32(pts[0].X)+0.5), uintptrOfFloat(float32(pts[0].Y)+0.5),
		uintptrOfFloat(float32(pts[1].X)+0.5), uintptrOfFloat(float32(pts[1].Y)+0.5))
	for i := 2; i < len(pts); i++ {
		gdipAddPathLine.Call(path, uintptrOfFloat(float32(pts[i-1].X)+0.5), uintptrOfFloat(float32(pts[i-1].Y)+0.5),
			uintptrOfFloat(float32(pts[i].X)+0.5), uintptrOfFloat(float32(pts[i].Y)+0.5))
	}
	if close {
		gdipClosePathFigure.Call(path)
	}
	gdipDrawPath.Call(g, pen, path)
}

// aaFillPolygon 用实心多边形绘制星标等。
func aaFillPolygon(dc uintptr, pts []wapi.POINT, color uint32) {
	if len(pts) < 3 {
		return
	}
	g, release := aaGraphics(dc)
	if g == 0 {
		return
	}
	defer release()
	var brush uintptr
	if ok, _, _ := gdipCreateSolidFill.Call(uintptr(argb(color)), uintptrOfPtr(&brush)); ok != 0 || brush == 0 {
		return
	}
	defer gdipDeleteBrush.Call(brush)
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	gdipAddPathLine.Call(path, uintptrOfFloat(float32(pts[0].X)+0.5), uintptrOfFloat(float32(pts[0].Y)+0.5),
		uintptrOfFloat(float32(pts[1].X)+0.5), uintptrOfFloat(float32(pts[1].Y)+0.5))
	for i := 2; i < len(pts); i++ {
		gdipAddPathLine.Call(path, uintptrOfFloat(float32(pts[i-1].X)+0.5), uintptrOfFloat(float32(pts[i-1].Y)+0.5),
			uintptrOfFloat(float32(pts[i].X)+0.5), uintptrOfFloat(float32(pts[i].Y)+0.5))
	}
	gdipClosePathFigure.Call(path)
	gdipFillPath.Call(g, brush, path)
}

// aaGraphics 创建并配置抗锯齿 Graphics（失败返回 0）。
func aaGraphics(dc uintptr) (uintptr, func()) {
	if !aaInit() || dc == 0 {
		return 0, func() {}
	}
	var g uintptr
	if ok, _, _ := gdipCreateFromHDC.Call(dc, uintptrOfPtr(&g)); ok != 0 || g == 0 {
		return 0, func() {}
	}
	gdipSetSmoothingMode.Call(g, 4)
	gdipSetPixelOffsetMode.Call(g, 2)
	// 32bpp 透明表面上使用 AntiAliasGridFit，避免 ClearType 破坏像素 Alpha。
	gdipSetTextRenderingHint.Call(g, 3)
	return g, func() { gdipDeleteGraphics.Call(g) }
}

// ---------- 具体图标 ----------

// ---------- 13×13 标准图标画布（GDI+ 半像素对齐 + 圆头圆角画笔） ----------

var (
	gdipDrawEllipse          = gdiplusDLL.NewProc("GdipDrawEllipse")
	gdipAddPathBezier        = gdiplusDLL.NewProc("GdipAddPathBezier")
	gdipSetTextRenderingHint = gdiplusDLL.NewProc("GdipSetTextRenderingHint")
	gdipSetPenStartCap       = gdiplusDLL.NewProc("GdipSetPenStartCap")
	gdipSetPenEndCap         = gdiplusDLL.NewProc("GdipSetPenEndCap")
	gdipSetPenLineJoin       = gdiplusDLL.NewProc("GdipSetPenLineJoin")
)

// v4IconCanvas 是 13×13 逻辑网格上的图标画布：
// 原点取整到物理像素、PixelOffsetModeHalf 让 .5 坐标落在像素中心。
type v4IconCanvas struct {
	g     uintptr
	pen   uintptr
	x0    float64
	y0    float64
	scale float64
}

// v4IconBegin 创建图标画布；返回的 release 必须调用（释放画笔与 Graphics）。
func v4IconBegin(dc uintptr, r wapi.RECT, color uint32) (*v4IconCanvas, func()) {
	if !aaInit() || dc == 0 {
		return &v4IconCanvas{scale: 1}, func() {}
	}
	var g uintptr
	if ok, _, _ := gdipCreateFromHDC.Call(dc, uintptrOfPtr(&g)); ok != 0 || g == 0 {
		return &v4IconCanvas{scale: 1}, func() {}
	}
	gdipSetSmoothingMode.Call(g, 4)   // AntiAlias
	gdipSetPixelOffsetMode.Call(g, 4) // Half：坐标映射到像素中心
	scale := float64(r.Bottom-r.Top) / 13.0
	if scale <= 0 {
		scale = 1
	}
	width := 1.0
	if scale > 1.1 {
		width = 1.15 * scale
	}
	var pen uintptr
	gdipCreatePen1.Call(uintptr(argb(color)), uintptrOfFloat(float32(width)), 2, uintptrOfPtr(&pen))
	if pen != 0 {
		gdipSetPenStartCap.Call(pen, 2)
		gdipSetPenEndCap.Call(pen, 2)
		gdipSetPenLineJoin.Call(pen, 2)
	}
	c := &v4IconCanvas{g: g, pen: pen, x0: math.Round(float64(r.Left)), y0: math.Round(float64(r.Top)), scale: scale}
	return c, func() {
		if pen != 0 {
			gdipDeletePen.Call(pen)
		}
		gdipDeleteGraphics.Call(g)
	}
}

func (c *v4IconCanvas) px(v float64) float32 { return float32(c.x0 + v*c.scale) }
func (c *v4IconCanvas) py(v float64) float32 { return float32(c.y0 + v*c.scale) }

// line 画一条逻辑坐标直线。
func (c *v4IconCanvas) line(x1, y1, x2, y2 float64) {
	if c.pen == 0 {
		return
	}
	gdipDrawLine.Call(c.g, c.pen, uintptrOfFloat(c.px(x1)), uintptrOfFloat(c.py(y1)),
		uintptrOfFloat(c.px(x2)), uintptrOfFloat(c.py(y2)))
}

// stroke 用给定点序列构造路径并描边（可闭合）。
func (c *v4IconCanvas) stroke(points [][2]float64, closed bool) {
	if c.pen == 0 || len(points) < 2 {
		return
	}
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	gdipAddPathLine.Call(path, uintptrOfFloat(c.px(points[0][0])), uintptrOfFloat(c.py(points[0][1])),
		uintptrOfFloat(c.px(points[1][0])), uintptrOfFloat(c.py(points[1][1])))
	for i := 2; i < len(points); i++ {
		gdipAddPathLine.Call(path, uintptrOfFloat(c.px(points[i-1][0])), uintptrOfFloat(c.py(points[i-1][1])),
			uintptrOfFloat(c.px(points[i][0])), uintptrOfFloat(c.py(points[i][1])))
	}
	if closed {
		gdipClosePathFigure.Call(path)
	}
	gdipDrawPath.Call(c.g, c.pen, path)
}

// roundRect 描边圆角矩形（逻辑坐标）。
func (c *v4IconCanvas) roundRect(x, y, w, h, radius float64) {
	if c.pen == 0 {
		return
	}
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	d := radius * 2
	arcs := [][4]float64{{x, y, d, d}, {x + w - d, y, d, d}, {x + w - d, y + h - d, d, d}, {x, y + h - d, d, d}}
	starts := [][2]float64{{180, 90}, {270, 90}, {0, 90}, {90, 90}}
	for i, a := range arcs {
		gdipAddPathArc.Call(path, uintptrOfFloat(c.px(a[0])), uintptrOfFloat(c.py(a[1])),
			uintptrOfFloat(float32(a[2]*c.scale)), uintptrOfFloat(float32(a[3]*c.scale)),
			uintptrOfFloat(float32(starts[i][0])), uintptrOfFloat(float32(starts[i][1])))
	}
	gdipClosePathFigure.Call(path)
	gdipDrawPath.Call(c.g, c.pen, path)
}

// bezier 画三次贝塞尔。
func (c *v4IconCanvas) bezier(x1, y1, x2, y2, x3, y3, x4, y4 float64) {
	if c.pen == 0 {
		return
	}
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	gdipAddPathBezier.Call(path, uintptrOfFloat(c.px(x1)), uintptrOfFloat(c.py(y1)),
		uintptrOfFloat(c.px(x2)), uintptrOfFloat(c.py(y2)),
		uintptrOfFloat(c.px(x3)), uintptrOfFloat(c.py(y3)),
		uintptrOfFloat(c.px(x4)), uintptrOfFloat(c.py(y4)))
	gdipDrawPath.Call(c.g, c.pen, path)
}

// ellipse 以圆心 + 半径画椭圆。
func (c *v4IconCanvas) ellipse(cx, cy, rx, ry float64) {
	if c.pen == 0 {
		return
	}
	gdipDrawEllipse.Call(c.g, c.pen, uintptrOfFloat(c.px(cx-rx)), uintptrOfFloat(c.py(cy-ry)),
		uintptrOfFloat(float32(2*rx*c.scale)), uintptrOfFloat(float32(2*ry*c.scale)))
}

// v4Chevron 绘制折叠箭头：13×13 网格中心 (6.5,6.5)。
func v4Chevron(dc uintptr, r wapi.RECT, open bool, color uint32) {
	c, release := v4IconBegin(dc, r, color)
	defer release()
	if c.pen == 0 {
		return
	}
	if open {
		c.stroke([][2]float64{{3.8, 5.2}, {6.5, 8.0}, {9.2, 5.2}}, false)
		return
	}
	c.stroke([][2]float64{{5.0, 3.8}, {7.8, 6.5}, {5.0, 9.2}}, false)
}

// arc 向路径追加一段椭圆弧（逻辑坐标）。
func (c *v4IconCanvas) arc(path uintptr, x, y, w, h, start, sweep float64) {
	gdipAddPathArc.Call(path, uintptrOfFloat(c.px(x)), uintptrOfFloat(c.py(y)),
		uintptrOfFloat(float32(w*c.scale)), uintptrOfFloat(float32(h*c.scale)),
		uintptrOfFloat(float32(start)), uintptrOfFloat(float32(sweep)))
}

func (c *v4IconCanvas) pathLine(path uintptr, x1, y1, x2, y2 float64) {
	gdipAddPathLine.Call(path, uintptrOfFloat(c.px(x1)), uintptrOfFloat(c.py(y1)),
		uintptrOfFloat(c.px(x2)), uintptrOfFloat(c.py(y2)))
}

// v4FolderIcon 文件夹：10×8 折耳框，中心 (6.5,6.5)。
func v4FolderIcon(dc uintptr, r wapi.RECT, color uint32) {
	c, release := v4IconBegin(dc, r, color)
	defer release()
	if c.pen == 0 {
		return
	}
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	c.arc(path, 1.5, 2.5, 2.0, 2.0, 180, 90)
	c.pathLine(path, 2.5, 2.5, 4.8, 2.5)
	c.pathLine(path, 4.8, 2.5, 6.0, 4.0)
	c.pathLine(path, 6.0, 4.0, 10.5, 4.0)
	c.arc(path, 9.5, 4.0, 2.0, 2.0, 270, 90)
	c.pathLine(path, 11.5, 5.0, 11.5, 9.5)
	c.arc(path, 9.5, 8.5, 2.0, 2.0, 0, 90)
	c.pathLine(path, 10.5, 10.5, 2.5, 10.5)
	c.arc(path, 1.5, 8.5, 2.0, 2.0, 90, 90)
	gdipClosePathFigure.Call(path)
	gdipDrawPath.Call(c.g, c.pen, path)
}

// v4TableIcon 表：圆角外框 + 表头横线 + 表体竖线。
func v4TableIcon(dc uintptr, r wapi.RECT, color uint32) {
	c, release := v4IconBegin(dc, r, color)
	defer release()
	if c.pen == 0 {
		return
	}
	c.roundRect(1.5, 2.5, 10.0, 8.0, 1.2)
	c.line(1.5, 5.5, 11.5, 5.5)
	c.line(5.5, 5.5, 5.5, 10.5)
}

// v4ViewIcon 视图：双贝塞尔眼球 + 中心瞳孔。
func v4ViewIcon(dc uintptr, r wapi.RECT, color uint32) {
	c, release := v4IconBegin(dc, r, color)
	defer release()
	if c.pen == 0 {
		return
	}
	// 眼睛外廓为单一闭合路径（上下两条三次贝塞尔 + CloseFigure）。
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	gdipAddPathBezier.Call(path, uintptrOfFloat(c.px(1.0)), uintptrOfFloat(c.py(6.5)),
		uintptrOfFloat(c.px(3.2)), uintptrOfFloat(c.py(2.5)),
		uintptrOfFloat(c.px(9.8)), uintptrOfFloat(c.py(2.5)),
		uintptrOfFloat(c.px(12.0)), uintptrOfFloat(c.py(6.5)))
	gdipAddPathBezier.Call(path, uintptrOfFloat(c.px(12.0)), uintptrOfFloat(c.py(6.5)),
		uintptrOfFloat(c.px(9.8)), uintptrOfFloat(c.py(10.5)),
		uintptrOfFloat(c.px(3.2)), uintptrOfFloat(c.py(10.5)),
		uintptrOfFloat(c.px(1.0)), uintptrOfFloat(c.py(6.5)))
	gdipClosePathFigure.Call(path)
	gdipDrawPath.Call(c.g, c.pen, path)
	c.ellipse(6.5, 6.5, 1.6, 1.6)
}

// v4FunctionIcon 函数：矢量 fx（不依赖字体）。
func v4FunctionIcon(dc uintptr, r wapi.RECT, color uint32) {
	c, release := v4IconBegin(dc, r, color)
	defer release()
	if c.pen == 0 {
		return
	}
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	gdipAddPathBezier.Call(path, uintptrOfFloat(c.px(6.8)), uintptrOfFloat(c.py(2.6)),
		uintptrOfFloat(c.px(5.3)), uintptrOfFloat(c.py(2.2)),
		uintptrOfFloat(c.px(4.6)), uintptrOfFloat(c.py(2.9)),
		uintptrOfFloat(c.px(4.4)), uintptrOfFloat(c.py(4.6)))
	c.pathLine(path, 4.4, 4.6, 3.8, 8.6)
	gdipAddPathBezier.Call(path, uintptrOfFloat(c.px(3.8)), uintptrOfFloat(c.py(8.6)),
		uintptrOfFloat(c.px(3.6)), uintptrOfFloat(c.py(10.2)),
		uintptrOfFloat(c.px(2.9)), uintptrOfFloat(c.py(10.7)),
		uintptrOfFloat(c.px(2.0)), uintptrOfFloat(c.py(10.3)))
	gdipDrawPath.Call(c.g, c.pen, path)
	c.line(2.5, 5.5, 6.2, 5.5)
	c.line(7.5, 5.5, 11.0, 9.5)
	c.line(11.0, 5.5, 7.5, 9.5)
}

// v4ProcedureIcon 存储过程：三行脚本 + 右下运行三角。
func v4ProcedureIcon(dc uintptr, r wapi.RECT, color uint32) {
	c, release := v4IconBegin(dc, r, color)
	defer release()
	if c.pen == 0 {
		return
	}
	c.line(1.5, 2.5, 11.5, 2.5)
	c.line(1.5, 6.5, 6.5, 6.5)
	c.line(1.5, 10.5, 6.5, 10.5)
	var path uintptr
	if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok != 0 || path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	c.pathLine(path, 8.5, 5.5, 11.5, 8.0)
	c.pathLine(path, 11.5, 8.0, 8.5, 10.5)
	gdipClosePathFigure.Call(path)
	gdipDrawPath.Call(c.g, c.pen, path)
}

// v4TriggerIcon 触发器：居中闪电（13×13 网格内收敛）。
func v4TriggerIcon(dc uintptr, r wapi.RECT, color uint32) {
	c, release := v4IconBegin(dc, r, color)
	defer release()
	if c.pen == 0 {
		return
	}
	c.stroke([][2]float64{{7.6, 2.6}, {4.4, 6.6}, {6.4, 6.6}, {5.4, 10.4}, {8.6, 6.2}, {6.6, 6.2}}, true)
}

// v4DatabaseIcon 圆柱数据库。
func v4DatabaseIcon(dc uintptr, r wapi.RECT, color uint32) {
	x, y, w, h := r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top
	aaPolyline(dc, []wapi.POINT{
		{X: x, Y: y + h/4}, {X: x + w/2, Y: y + h/8}, {X: x + w, Y: y + h/4},
		{X: x + w, Y: y + h*3/4}, {X: x + w/2, Y: y + h*7/8}, {X: x, Y: y + h*3/4},
	}, color, 1.3, true)
	aaLine(dc, x, y+h/4, x+w, y+h/4, color, 1.2)
}

// v4StarIcon 星标：filled=true 实心。
func v4StarIcon(dc uintptr, r wapi.RECT, color uint32, filled bool) {
	cx, cy := float64(r.Left+r.Right)/2, float64(r.Top+r.Bottom)/2
	outer := float64(min(r.Right-r.Left, r.Bottom-r.Top)) / 2
	inner := outer * 0.44
	var pts []wapi.POINT
	for i := 0; i < 10; i++ {
		angle := -math.Pi/2 + float64(i)*math.Pi/5
		radius := outer
		if i%2 == 1 {
			radius = inner
		}
		pts = append(pts, wapi.POINT{X: int32(cx + radius*math.Cos(angle)), Y: int32(cy + radius*math.Sin(angle))})
	}
	if filled {
		aaFillPolygon(dc, pts, color)
		return
	}
	aaPolyline(dc, pts, color, 1.2, true)
}

// v4ClockIcon 线框时钟。
func v4ClockIcon(dc uintptr, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	radius := min(r.Right-r.Left, r.Bottom-r.Top)/2 - 1
	aaCircleStroke(dc, cx, cy, radius, color, 1.3)
	aaLine(dc, cx, cy, cx, cy-radius/2, color, 1.2)
	aaLine(dc, cx, cy, cx+radius/2, cy+radius/4, color, 1.2)
}

// v4SearchIcon 放大镜。
func v4SearchIcon(dc uintptr, r wapi.RECT, color uint32) {
	w := r.Right - r.Left
	cy := r.Top + w*2/5
	aaCircleStroke(dc, r.Left+w/2-w/10, cy, w/3, color, 1.3)
	aaLine(dc, r.Left+w/2+w/6, r.Top+int32(float64(w)*0.62), r.Right, r.Bottom, color, 1.5)
}

// v4RefreshIcon 环形箭头（约 300° 圆弧 + 箭头）。
func v4RefreshIcon(dc uintptr, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	radius := min(r.Right-r.Left, r.Bottom-r.Top)/2 - 1
	g, release := aaGraphics(dc)
	if g != 0 {
		var pen uintptr
		if ok, _, _ := gdipCreatePen1.Call(uintptr(argb(color)), uintptrOfFloat(1.4), 2, uintptrOfPtr(&pen)); ok == 0 && pen != 0 {
			var path uintptr
			if ok, _, _ := gdipCreatePath.Call(0, uintptrOfPtr(&path)); ok == 0 && path != 0 {
				gdipAddPathArc.Call(path, uintptrOfFloat(float32(cx-radius)), uintptrOfFloat(float32(cy-radius)),
					uintptrOfFloat(float32(radius*2)), uintptrOfFloat(float32(radius*2)), uintptrOfFloat(-50), uintptrOfFloat(300))
				gdipDrawPath.Call(g, pen, path)
				gdipDeletePath.Call(path)
			}
			gdipDeletePen.Call(pen)
		}
		release()
	}
	aaPolyline(dc, []wapi.POINT{{X: cx + radius/2, Y: r.Top}, {X: cx + radius, Y: r.Top + radius/2}, {X: cx + radius/3, Y: r.Top + radius}}, color, 1.4, false)
}

// v4PlusIcon 加号。
func v4PlusIcon(dc uintptr, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	half := min(r.Right-r.Left, r.Bottom-r.Top) / 3
	aaLine(dc, cx-half, cy, cx+half, cy, color, 1.5)
	aaLine(dc, cx, cy-half, cx, cy+half, color, 1.5)
}

// uintptrOfPtr 把任意指针转为 uintptr（GDI+ 出参）。
func uintptrOfPtr[T any](v *T) uintptr { return uintptr(unsafe.Pointer(v)) }

// 补充 GDI+ 入口（主线已有 var 块未包含）。
var (
	gdipDrawLine        = gdiplusDLL.NewProc("GdipDrawLine")
	gdipAddPathLine     = gdiplusDLL.NewProc("GdipAddPathLine")
	gdipSetPenDashStyle = gdiplusDLL.NewProc("GdipSetPenDashStyle")
	gdipCreateLineBrush = gdiplusDLL.NewProc("GdipCreateLineBrush")
)
