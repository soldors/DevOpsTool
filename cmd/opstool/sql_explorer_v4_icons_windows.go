package main

// Object browser icons use the shared antialiased path renderer.

import (
	"math"

	"github.com/twgh/xcgui/wapi"
)

// aaLine 绘制抗锯齿直线（1.5 逻辑像素笔宽）。
func aaLine(dc uintptr, x1, y1, x2, y2 int32, color uint32, width float32) {
	DrawAALine(dc, x1, y1, x2, y2, color, width)
}

// aaCircleFill 绘制实心圆（状态灯）。
func aaCircleFill(dc uintptr, cx, cy, r int32, color uint32) {
	FillAACircle(dc, cx, cy, r, color)
}

// aaCircleStroke 绘制空心圆（时钟/放大镜外圈）。
func aaCircleStroke(dc uintptr, cx, cy, r int32, color uint32, width float32) {
	StrokeAACircle(dc, cx, cy, r, color, width)
}

// aaPolyline 按点序列画折线（箭头、星标、网格）。
func aaPolyline(dc uintptr, pts []wapi.POINT, color uint32, width float32, close bool) {
	DrawAAPolyline(dc, pts, color, width, close)
}

// DrawAAPolyline 将折线作为单一路径合成，避免转角反复叠色。
func DrawAAPolyline(dc uintptr, pts []wapi.POINT, color uint32, width float32, close bool) {
	drawSDFPath(dc, iconPoints(pts), color, float64(width), close, false)
}

// aaFillPolygon 用实心多边形绘制星标等。
func aaFillPolygon(dc uintptr, pts []wapi.POINT, color uint32) {
	drawSDFPath(dc, iconPoints(pts), color, 0, true, true)
}

func iconPoints(pts []wapi.POINT) []iconPoint {
	points := make([]iconPoint, len(pts))
	for i, p := range pts {
		points[i] = iconPoint{float64(p.X) + 0.5, float64(p.Y) + 0.5}
	}
	return points
}

// v4IconCanvas normalizes legacy outline coordinates into a 16px icon
// viewport with the shared 1.5px stroke weight.
type v4IconCanvas struct {
	dc    uintptr
	color uint32
	x0    float64
	y0    float64
	scale float64
	width float64
}

func v4IconBegin(dc uintptr, r wapi.RECT, color uint32) v4IconCanvas {
	size := float64(min(r.Right-r.Left, r.Bottom-r.Top))
	return v4IconCanvas{dc: dc, color: color, x0: float64(r.Left), y0: float64(r.Top),
		scale: size / 13, width: size * IconStrokeWidth / IconGridSize}
}

func (c v4IconCanvas) draw(points []iconPoint, closed bool) {
	for i := range points {
		points[i] = iconPoint{c.x0 + points[i].x*c.scale, c.y0 + points[i].y*c.scale}
	}
	drawSDFPath(c.dc, points, c.color, c.width, closed, false)
}

func (c v4IconCanvas) line(x1, y1, x2, y2 float64) {
	c.draw([]iconPoint{{x1, y1}, {x2, y2}}, false)
}

func (c v4IconCanvas) stroke(points [][2]float64, closed bool) {
	outline := make([]iconPoint, len(points))
	for i, p := range points {
		outline[i] = iconPoint{p[0], p[1]}
	}
	c.draw(outline, closed)
}

func (c v4IconCanvas) roundedOutline(x, y, w, h, radius float64) {
	c.draw(iconRoundedOutline(x, y, w, h, radius), true)
}

func (c v4IconCanvas) ellipse(cx, cy, rx, ry float64) {
	c.draw(appendIconArc(nil, cx-rx, cy-ry, 2*rx, 2*ry, 0, 360), true)
}

func appendIconArc(points []iconPoint, x, y, w, h, start, sweep float64) []iconPoint {
	steps := max(2, int(math.Ceil(math.Abs(sweep)/12)))
	for i := 0; i <= steps; i++ {
		angle := (start + sweep*float64(i)/float64(steps)) * math.Pi / 180
		points = append(points, iconPoint{x + w*(1+math.Cos(angle))/2, y + h*(1+math.Sin(angle))/2})
	}
	return points
}

func iconRoundedOutline(x, y, w, h, radius float64) []iconPoint {
	r := min(radius, w/2, h/2)
	d := 2 * r
	points := appendIconArc(nil, x, y, d, d, 180, 90)
	points = appendIconArc(points, x+w-d, y, d, d, 270, 90)
	points = appendIconArc(points, x+w-d, y+h-d, d, d, 0, 90)
	return appendIconArc(points, x, y+h-d, d, d, 90, 90)
}

func appendIconBezier(points []iconPoint, a, b, c, d iconPoint) []iconPoint {
	const steps = 10
	for i := 0; i <= steps; i++ {
		t := float64(i) / steps
		s := 1 - t
		points = append(points, iconPoint{
			s*s*s*a.x + 3*s*s*t*b.x + 3*s*t*t*c.x + t*t*t*d.x,
			s*s*s*a.y + 3*s*s*t*b.y + 3*s*t*t*c.y + t*t*t*d.y,
		})
	}
	return points
}

// v4Chevron 绘制折叠箭头：13×13 网格中心 (6.5,6.5)。
func v4Chevron(dc uintptr, r wapi.RECT, open bool, color uint32) {
	c := v4IconBegin(dc, r, color)
	if open {
		c.stroke([][2]float64{{3.8, 5.2}, {6.5, 8.0}, {9.2, 5.2}}, false)
		return
	}
	c.stroke([][2]float64{{5.0, 3.8}, {7.8, 6.5}, {5.0, 9.2}}, false)
}

// v4FolderIcon 文件夹：10×8 折耳框，中心 (6.5,6.5)。
func v4FolderIcon(dc uintptr, r wapi.RECT, color uint32) {
	c := v4IconBegin(dc, r, color)
	outline := appendIconArc(nil, 1.5, 2.5, 2, 2, 180, 90)
	outline = append(outline, iconPoint{4.8, 2.5}, iconPoint{6, 4})
	outline = appendIconArc(outline, 9.5, 4, 2, 2, 270, 90)
	outline = appendIconArc(outline, 9.5, 8.5, 2, 2, 0, 90)
	outline = appendIconArc(outline, 1.5, 8.5, 2, 2, 90, 90)
	c.draw(outline, true)
}

// v4TableIcon 表：圆角外框 + 表头横线 + 表体竖线。
func v4TableIcon(dc uintptr, r wapi.RECT, color uint32) {
	c := v4IconBegin(dc, r, color)
	c.roundedOutline(1.5, 2.5, 10.0, 8.0, 1.2)
	c.line(1.5, 5.5, 11.5, 5.5)
	c.line(5.5, 5.5, 5.5, 10.5)
}

// v4ViewIcon 视图：双贝塞尔眼球 + 中心瞳孔。
func v4ViewIcon(dc uintptr, r wapi.RECT, color uint32) {
	c := v4IconBegin(dc, r, color)
	outline := appendIconBezier(nil, iconPoint{1, 6.5}, iconPoint{3.2, 2.5}, iconPoint{9.8, 2.5}, iconPoint{12, 6.5})
	outline = appendIconBezier(outline, iconPoint{12, 6.5}, iconPoint{9.8, 10.5}, iconPoint{3.2, 10.5}, iconPoint{1, 6.5})
	c.draw(outline, true)
	c.ellipse(6.5, 6.5, 1.6, 1.6)
}

// v4FunctionIcon 函数：矢量 fx（不依赖字体）。
func v4FunctionIcon(dc uintptr, r wapi.RECT, color uint32) {
	c := v4IconBegin(dc, r, color)
	outline := appendIconBezier(nil, iconPoint{6.8, 2.6}, iconPoint{5.3, 2.2}, iconPoint{4.6, 2.9}, iconPoint{4.4, 4.6})
	outline = appendIconBezier(outline, iconPoint{3.8, 8.6}, iconPoint{3.6, 10.2}, iconPoint{2.9, 10.7}, iconPoint{2, 10.3})
	c.draw(outline, false)
	c.line(2.5, 5.5, 6.2, 5.5)
	c.line(7.5, 5.5, 11, 9.5)
	c.line(11, 5.5, 7.5, 9.5)
}

// v4ProcedureIcon 存储过程：三行脚本 + 右下运行三角。
func v4ProcedureIcon(dc uintptr, r wapi.RECT, color uint32) {
	c := v4IconBegin(dc, r, color)
	c.line(1.5, 2.5, 11.5, 2.5)
	c.line(1.5, 6.5, 6.5, 6.5)
	c.line(1.5, 10.5, 6.5, 10.5)
	c.stroke([][2]float64{{8.5, 5.5}, {11.5, 8}, {8.5, 10.5}}, true)
}

// v4TriggerIcon 触发器：居中闪电（13×13 网格内收敛）。
func v4TriggerIcon(dc uintptr, r wapi.RECT, color uint32) {
	c := v4IconBegin(dc, r, color)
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
	cx, cy := float64(r.Left+r.Right)/2, float64(r.Top+r.Bottom)/2
	radius := float64(min(r.Right-r.Left, r.Bottom-r.Top))/2 - 1
	outline := appendIconArc(nil, cx-radius, cy-radius, radius*2, radius*2, -50, 300)
	drawSDFPath(dc, outline, color, IconStrokeWidth, false, false)
	drawSDFPath(dc, []iconPoint{{cx + radius/2, float64(r.Top)}, {cx + radius, float64(r.Top) + radius/2},
		{cx + radius/3, float64(r.Top) + radius}}, color, IconStrokeWidth, false, false)
}

// v4PlusIcon 加号。
func v4PlusIcon(dc uintptr, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	half := min(r.Right-r.Left, r.Bottom-r.Top) / 3
	aaLine(dc, cx-half, cy, cx+half, cy, color, 1.5)
	aaLine(dc, cx, cy-half, cx, cy+half, color, 1.5)
}
