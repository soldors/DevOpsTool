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
	return g, func() { gdipDeleteGraphics.Call(g) }
}

// ---------- 具体图标 ----------

// v4Chevron 绘制折叠箭头：open=true 时朝下，否则朝右。
func v4Chevron(dc uintptr, r wapi.RECT, open bool, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	size := min(r.Right-r.Left, r.Bottom-r.Top) / 4
	if open {
		aaPolyline(dc, []wapi.POINT{{X: cx - size, Y: cy - size/2}, {X: cx, Y: cy + size/2}, {X: cx + size, Y: cy - size/2}}, color, 1.5, false)
		return
	}
	aaPolyline(dc, []wapi.POINT{{X: cx - size/2, Y: cy - size}, {X: cx + size/2, Y: cy}, {X: cx - size/2, Y: cy + size}}, color, 1.5, false)
}

// v4FolderIcon 线框文件夹。
func v4FolderIcon(dc uintptr, r wapi.RECT, color uint32) {
	// 墨迹严格填满目标框（顶边 = tab 顶、底边 = 框底），中心即框中心。
	x, y, w, h := r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top
	aaPolyline(dc, []wapi.POINT{
		{X: x, Y: y + h/3}, {X: x, Y: y}, {X: x + w*2/5, Y: y},
		{X: x + w/2, Y: y + h/6}, {X: x + w, Y: y + h/6},
		{X: x + w, Y: y + h}, {X: x, Y: y + h},
	}, color, 1.4, true)
}

// v4TableIcon 线框网格表。
func v4TableIcon(dc uintptr, r wapi.RECT, color uint32) {
	x, y, w, h := r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top
	aaPolyline(dc, []wapi.POINT{{X: x, Y: y}, {X: x + w, Y: y}, {X: x + w, Y: y + h}, {X: x, Y: y + h}}, color, 1.3, true)
	aaLine(dc, x, y+h/3, x+w, y+h/3, color, 1.2)
	aaLine(dc, x, y+2*h/3, x+w, y+2*h/3, color, 1.2)
	aaLine(dc, x+w/3, y, x+w/3, y+h, color, 1.2)
	aaLine(dc, x+2*w/3, y, x+2*w/3, y+h, color, 1.2)
}

// v4ViewIcon 线框眼睛（视图）。
func v4ViewIcon(dc uintptr, r wapi.RECT, color uint32) {
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	w := (r.Right - r.Left) / 2
	h := (r.Bottom - r.Top) / 3
	aaPolyline(dc, []wapi.POINT{{X: cx - w, Y: cy}, {X: cx, Y: cy - h}, {X: cx + w, Y: cy}, {X: cx, Y: cy + h}}, color, 1.3, true)
	aaCircleStroke(dc, cx, cy, min(w, h)/2, color, 1.2)
	aaCircleFill(dc, cx, cy, max(1, min(w, h)/4), color)
}

// v4FunctionIcon 线框函数（f 形折线）。
func v4FunctionIcon(dc uintptr, r wapi.RECT, color uint32) {
	x, y, w, h := r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top
	aaPolyline(dc, []wapi.POINT{
		{X: x + w*2/3, Y: y}, {X: x + w/2, Y: y}, {X: x + w/2, Y: y + h},
		{X: x, Y: y + h*2/3}, {X: x + w, Y: y + h*2/3},
	}, color, 1.3, false)
}

// v4ProcedureIcon 线框过程（括号 + 点）。
func v4ProcedureIcon(dc uintptr, r wapi.RECT, color uint32) {
	x, y, w, h := r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top
	aaPolyline(dc, []wapi.POINT{{X: x + w/4, Y: y}, {X: x, Y: y}, {X: x, Y: y + h}, {X: x + w/4, Y: y + h}}, color, 1.3, false)
	aaPolyline(dc, []wapi.POINT{{X: x + w*3/4, Y: y}, {X: x + w, Y: y}, {X: x + w, Y: y + h}, {X: x + w*3/4, Y: y + h}}, color, 1.3, false)
	aaCircleFill(dc, x+w/2, (y+y+h)/2, max(1, w/8), color)
}

// v4TriggerIcon 线框触发器（闪电）。
func v4TriggerIcon(dc uintptr, r wapi.RECT, color uint32) {
	x, y, w, h := r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top
	aaPolyline(dc, []wapi.POINT{
		{X: x + w*3/5, Y: y}, {X: x + w/5, Y: y + h/2}, {X: x + w/2, Y: y + h/2},
		{X: x + w*2/5, Y: y + h}, {X: x + w*4/5, Y: y + h*3/7}, {X: x + w/2, Y: y + h*3/7},
	}, color, 1.3, true)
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
