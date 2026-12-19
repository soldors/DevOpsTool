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
func (i iconScale) x(g float64) int32 { return i.r.Left + int32(math.Round(g/24*float64(i.size))) }
func (i iconScale) y(g float64) int32 { return i.r.Top + int32(math.Round(g/24*float64(i.size))) }

func (i iconScale) strokeWidth() float64 {
	return float64(i.size) * IconStrokeWidth / IconGridSize
}

func (i iconScale) pen() int32 { return max(1, int32(math.Round(i.strokeWidth()))) }

type iconPoint struct{ x, y float64 }

func (i iconScale) path(dc uintptr, _ nativePainter, color uint32, outline ...iconPoint) {
	points := make([]iconPoint, len(outline))
	for n, point := range outline {
		points[n] = iconPoint{float64(i.x(point.x)) + 0.5, float64(i.y(point.y)) + 0.5}
	}
	drawSDFPath(dc, points, color, i.strokeWidth(), false, false)
}

func (i iconScale) line(dc uintptr, p nativePainter, x1, y1, x2, y2 float64, color uint32) {
	DrawAALine(dc, i.x(x1), i.y(y1), i.x(x2), i.y(y2), color, float32(i.strokeWidth()))
}

func (i iconScale) ellipse(dc uintptr, p nativePainter, x1, y1, x2, y2 float64, color uint32) {
	left, top, right, bottom := i.x(x1), i.y(y1), i.x(x2), i.y(y2)
	strokeAAEllipse(dc, (left+right)/2, (top+bottom)/2, max(1, (right-left)/2), max(1, (bottom-top)/2), color, i.pen())
}

// rect 画缩放后的矩形边框（网格坐标）。
func (i iconScale) rect(dc uintptr, p nativePainter, x1, y1, x2, y2 float64, color uint32) {
	p.roundFrame(dc, wapi.RECT{Left: i.x(x1), Top: i.y(y1), Right: i.x(x2), Bottom: i.y(y2)}, 1, color, i.pen())
}

// ---- 具体图标（24 网格母版） ----

// iconSettings：齿轮（八齿环 + 中心孔），区别于旧的小圆点。
func iconSettings(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeSettings, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintSettingsIcon(dc, p, r, ink)
	})
}

func paintSettingsIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	var outline [33]iconPoint
	for k := 0; k < 8; k++ {
		angle := float64(k) * math.Pi / 4
		for j, radius := range [...]float64{8, 10, 10, 8} {
			a := angle + float64(2*j-3)*math.Pi/40
			outline[k*4+j] = iconPoint{12 + radius*math.Cos(a), 12 + radius*math.Sin(a)}
		}
	}
	outline[32] = outline[0]
	i.path(dc, p, color, outline[:]...)
	i.ellipse(dc, p, 9, 9, 15, 15, color)
}

func iconTheme(dc uintptr, p nativePainter, r wapi.RECT, dark bool, color uint32) {
	shape := shapeSun
	if dark {
		shape = shapeMoon
	}
	p.paintIcon(dc, r, shape, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintThemeIcon(dc, p, r, dark, ink)
	})
}

func paintThemeIcon(dc uintptr, p nativePainter, r wapi.RECT, dark bool, color uint32) {
	i := newIcon(p, r)
	if dark {
		// Closed crescent contour, with the concave side facing the upper right.
		i.path(dc, p, color, iconPoint{12, 3}, iconPoint{8, 5}, iconPoint{5, 8}, iconPoint{4, 12}, iconPoint{5, 16}, iconPoint{8, 19}, iconPoint{12, 20}, iconPoint{16, 19}, iconPoint{19, 16}, iconPoint{20, 12}, iconPoint{16, 14}, iconPoint{13, 13}, iconPoint{10, 10}, iconPoint{10, 6}, iconPoint{12, 3})
		return
	}
	i.ellipse(dc, p, 8, 8, 16, 16, color)
	for k := 0; k < 8; k++ {
		a := float64(k) * math.Pi / 4
		x, y := math.Cos(a), math.Sin(a)
		i.line(dc, p, 12+7*x, 12+7*y, 12+10*x, 12+10*y, color)
	}
}

// iconDatabase：堆叠圆柱。
func iconDatabase(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeDatabase, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintDatabaseIcon(dc, p, r, ink)
	})
}

func paintDatabaseIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.ellipse(dc, p, 5, 3, 19, 9, color)
	i.path(dc, p, color, iconPoint{5, 6}, iconPoint{5, 17}, iconPoint{7, 19}, iconPoint{12, 20}, iconPoint{17, 19}, iconPoint{19, 17}, iconPoint{19, 6})
	i.path(dc, p, color, iconPoint{5, 12}, iconPoint{8, 14}, iconPoint{12, 15}, iconPoint{16, 14}, iconPoint{19, 12})
}

// iconTable：表格（外框 + 表头横线 + 中竖线）。
func iconTable(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeTable, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintTableIcon(dc, p, r, ink)
	})
}

func paintTableIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.rect(dc, p, 4, 5, 20, 19, color)
	i.line(dc, p, 4, 9, 20, 9, color)
	i.line(dc, p, 12, 9, 12, 19, color)
}

// iconFile：文件（折角轮廓 + 两行文本线）。
func iconFile(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeFile, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintFileIcon(dc, p, r, ink)
	})
}

func paintFileIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.rect(dc, p, 6, 3, 18, 21, color)
	i.line(dc, p, 9, 11, 15, 11, color)
	i.line(dc, p, 9, 15, 15, 15, color)
}

// iconPlay：运行实心三角。
func iconPlay(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapePlay, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintPlayIcon(dc, p, r, ink)
	})
}

func paintPlayIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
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
	p.paintIcon(dc, r, shapeStop, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintStopIcon(dc, p, r, ink)
	})
}

func paintStopIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	p.fillRect(dc, wapi.RECT{Left: i.x(6), Top: i.y(6), Right: i.x(18), Bottom: i.y(18)}, color)
}

// iconSort：单独绘制的排序箭头（上/下），不再拼进字符串。
func iconSort(dc uintptr, p nativePainter, r wapi.RECT, asc bool, color uint32) {
	shape := shapeSortDown
	if asc {
		shape = shapeSortUp
	}
	p.paintIcon(dc, r, shape, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintSortIcon(dc, p, r, asc, ink)
	})
}

func paintSortIcon(dc uintptr, p nativePainter, r wapi.RECT, asc bool, color uint32) {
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
	p.paintIcon(dc, r, shapeExport, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintExportIcon(dc, p, r, ink)
	})
}

func paintExportIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.line(dc, p, 12, 4, 12, 15, color)
	i.line(dc, p, 7, 10, 12, 15, color)
	i.line(dc, p, 17, 10, 12, 15, color)
	i.line(dc, p, 5, 19, 19, 19, color)
}

// iconDetail：详情（分栏图形）。
func iconDetail(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeDetail, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintDetailIcon(dc, p, r, ink)
	})
}

func paintDetailIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.rect(dc, p, 4, 5, 20, 19, color)
	i.line(dc, p, 14, 5, 14, 19, color)
}

// ---- SFTP 抽屉图标（24 网格母版，16 逻辑像素渲染）----

// iconArrowUp：向上箭头（上级目录）。
func iconArrowUp(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeArrowUp, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{6, 11}, iconPoint{12, 5}, iconPoint{18, 11})
		i.line(dc, p, 12, 5, 12, 19, ink)
	})
}

// iconDownload：下箭头入托盘（行内下载）。
func iconDownload(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeDownload, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.line(dc, p, 12, 4, 12, 15, ink)
		i.path(dc, p, ink, iconPoint{7, 10}, iconPoint{12, 15}, iconPoint{17, 10})
		i.line(dc, p, 5, 19, 19, 19, ink)
	})
}

// iconUpload：上箭头出托盘（上传文件）。
func iconUpload(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeUpload, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{7, 9}, iconPoint{12, 4}, iconPoint{17, 9})
		i.line(dc, p, 12, 4, 12, 15, ink)
		i.line(dc, p, 5, 19, 19, 19, ink)
	})
}

// iconLink：上下双向箭头（跟随终端目录）。
func iconLink(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeLink, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.line(dc, p, 5, 8, 19, 8, ink)
		i.path(dc, p, ink, iconPoint{15, 4}, iconPoint{19, 8}, iconPoint{15, 12})
		i.line(dc, p, 19, 16, 5, 16, ink)
		i.path(dc, p, ink, iconPoint{9, 12}, iconPoint{5, 16}, iconPoint{9, 20})
	})
}

// iconEye：眼睛（显示隐藏文件）。
func iconEye(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeEye, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{3, 12}, iconPoint{6, 7.5}, iconPoint{9.5, 5.5}, iconPoint{12, 5},
			iconPoint{14.5, 5.5}, iconPoint{18, 7.5}, iconPoint{21, 12}, iconPoint{18, 16.5},
			iconPoint{14.5, 18.5}, iconPoint{12, 19}, iconPoint{9.5, 18.5}, iconPoint{6, 16.5}, iconPoint{3, 12})
		FillAACircle(dc, i.x(12), i.y(12), max(1, (i.x(15)-i.x(9))/2), ink)
	})
}

// iconEyeOff：斜杠眼睛（隐藏隐藏文件）。
func iconEyeOff(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeEyeOff, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{3, 12}, iconPoint{6, 7.5}, iconPoint{9.5, 5.5}, iconPoint{12, 5},
			iconPoint{14.5, 5.5}, iconPoint{18, 7.5}, iconPoint{21, 12}, iconPoint{18, 16.5},
			iconPoint{14.5, 18.5}, iconPoint{12, 19}, iconPoint{9.5, 18.5}, iconPoint{6, 16.5}, iconPoint{3, 12})
		i.line(dc, p, 4, 4, 20, 20, ink)
	})
}

// iconFolderUp：带向上箭头的文件夹（列表「..」上级目录项）。
func iconFolderUp(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeFolderUp, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{3, 19}, iconPoint{3, 6}, iconPoint{10, 6}, iconPoint{12, 8}, iconPoint{21, 8}, iconPoint{21, 19}, iconPoint{3, 19})
		i.path(dc, p, ink, iconPoint{8.5, 14}, iconPoint{12, 10.5}, iconPoint{15.5, 14})
		i.line(dc, p, 12, 10.5, 12, 16.5, ink)
	})
}

// iconSymlink：快捷方式箭头（指向目录的软链标记）。
func iconSymlink(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeSymlink, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{5, 19}, iconPoint{19, 5})
		i.path(dc, p, ink, iconPoint{10, 5}, iconPoint{19, 5}, iconPoint{19, 14})
	})
}
