package main

// D02/D03 · 布局引擎。
//
// 输入客户区物理像素矩形，按模块与窗口宽度（含紧凑阈值）计算各区域矩形。
// 采用单次 DPI 换算：逻辑值经 px() 变物理像素。布局常量见 theme_windows.go。

import "github.com/twgh/xcgui/wapi"

// layout 保存一次布局的全部区域（物理像素）。
type layout struct {
	client    wapi.RECT
	topBar    wapi.RECT
	statusBar wapi.RECT

	// SQL 模块
	sidebar      wapi.RECT // 对象浏览器
	sessionBar   wapi.RECT // 会话标签
	targetBar    wapi.RECT // 执行目标条
	toolbar      wapi.RECT // 执行工具栏
	connPicker   wapi.RECT
	findBar      wapi.RECT
	emptyCard    wapi.RECT // 无标签页空态卡片
	sqlEmpty     bool
	editor       wapi.RECT // 编辑器
	splitter     wapi.RECT // 分栏拖动条
	results      wapi.RECT // 结果区
	resultReveal wapi.RECT // 已收起结果区的展开入口
	inspector    wapi.RECT // 详情抽屉（右侧）
	inspectorOn  bool

	// 通用工作区（非 SQL 模块）
	workArea wapi.RECT

	compact bool
	width   int32 // 逻辑宽度
}

// computeLayout 计算当前模块布局。
func (d *nativeWindow) computeLayout(rect wapi.RECT) layout {
	p := d.px
	// 命中、绘制与提示统一使用客户区原点。
	w := rect.Right - rect.Left
	h := rect.Bottom - rect.Top
	l := layout{client: wapi.RECT{Right: w, Bottom: h}}
	l.width = d.unpx(w)
	// 紧凑阈值：1024 逻辑像素以下。
	l.compact = l.width < 1024

	topH := p(topBarHeight)
	statusH := p(statusBarHeight)
	l.topBar = wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: topH}
	l.statusBar = wapi.RECT{Left: 0, Top: h - statusH, Right: w, Bottom: h}
	body := wapi.RECT{Left: 0, Top: topH, Right: w, Bottom: h - statusH}

	if d.app.module == moduleSQL {
		d.layoutSQL(&l, body)
	} else {
		l.workArea = body
		if d.app.module == moduleAssets && d.app.inventory.detailsOpen && d.app.assetFor(d.app.assetSelection) != nil {
			width := min(p(detailsWidth), (body.Right-body.Left)/3)
			l.inspector = body
			l.inspector.Left = body.Right - width
			l.inspectorOn = true
			l.workArea.Right = l.inspector.Left
		}
	}
	return l
}

const editTableSQLCompactHeight = 96 // 约 4 行 + 内边距（逻辑像素）

func (d *nativeWindow) layoutSQL(l *layout, body wapi.RECT) {
	p := d.px
	sideW := p(sidebarDefault)
	if l.compact {
		sideW = p(sidebarCompact)
	}
	if d.explorerCollapsed && len(d.app.sessions) > 0 {
		sideW = 0 // 顶栏开关收起时完全释放左侧宽度（空态仍显示对象树）
	} else if d.hasSQLExplorer() && d.explorerWidth != 0 {
		sideW = p(d.clampExplorerWidth(d.explorerWidth, l.width))
	}
	l.sidebar = wapi.RECT{Left: body.Left, Top: body.Top, Right: body.Left + sideW, Bottom: body.Bottom}

	main := wapi.RECT{Left: l.sidebar.Right, Top: body.Top, Right: body.Right, Bottom: body.Bottom}
	// 0 个标签页：右侧合并为一张通高卡片，隐藏标签栏/工具栏/分隔条/结果区。
	if len(d.app.sessions) == 0 {
		if d.app.inspector {
			inspW := p(detailsWidth)
			if d.app.drawerWidth >= 240 {
				inspW = p(min(480, max(240, d.app.drawerWidth)))
			}
			l.inspector = wapi.RECT{Left: main.Right - inspW, Top: main.Top, Right: main.Right, Bottom: main.Bottom}
			l.inspectorOn = true
			main.Right -= inspW + p(1)
		}
		main.Left += p(12)
		main.Right -= p(12)
		main.Top += p(12)
		main.Bottom -= p(12)
		l.emptyCard = main
		l.sqlEmpty = true
		return
	}
	// 右侧详情抽屉：打开时从主区右侧切出 320 逻辑宽（窄屏压缩为浮层，这里用切分实现）。
	if d.app.inspector {
		inspW := p(detailsWidth)
		if d.app.drawerWidth >= 240 {
			inspW = p(min(480, max(240, d.app.drawerWidth)))
		}
		if main.Right-main.Left-inspW < p(360) {
			inspW = (main.Right - main.Left) / 3
		}
		l.inspector = wapi.RECT{Left: main.Right - inspW, Top: main.Top, Right: main.Right, Bottom: main.Bottom}
		l.inspectorOn = true
		main.Right -= inspW + p(1)
	}

	sessionH := p(sessionBarHeight)
	// v5：右侧工作区整体内缩 12px，两张卡片与拖拽间隙共享该边距。
	main.Left += p(12)
	main.Right -= p(12)
	main.Top += p(12)
	main.Bottom -= p(12)
	l.sessionBar = wapi.RECT{Left: main.Left, Top: main.Top, Right: main.Right, Bottom: main.Top + sessionH}

	// v5：目标条合并入会话条，这里保留空矩形以兼容既有引用。
	l.targetBar = wapi.RECT{Left: main.Left, Top: l.sessionBar.Bottom, Right: main.Right, Bottom: l.sessionBar.Bottom}

	toolbarH := p(sqlToolStripHeight)
	l.toolbar = wapi.RECT{Left: main.Left, Top: l.sessionBar.Bottom, Right: main.Right, Bottom: l.sessionBar.Bottom + toolbarH}

	content := wapi.RECT{Left: main.Left, Top: l.toolbar.Bottom, Right: main.Right, Bottom: main.Bottom}
	inner := content
	s := d.app.currentSession()
	showResults := s.resultPaneExpanded()
	splitH := p(splitterSize)
	resMin := p(resultsMinHeight)
	edMin := p(editorMinHeight)
	spare := inner.Bottom - inner.Top - splitH - resMin - edMin
	if !showResults {
		spare = inner.Bottom - inner.Top - edMin
	}
	if d.connPicker.open && d.sqlConnCount() > 0 {
		count := d.sqlConnCount()
		// Leave the editor and result grid their minimum heights. Show paging
		// controls when the full connection list cannot fit.
		n := min(count, int(max(1, (spare-p(8))/p(40))))
		h := int32(n)*p(40) + p(8)
		if n < count {
			n = max(1, int((spare-p(34))/p(40)))
			h = int32(n)*p(40) + p(34)
		}
		left := min(inner.Left+p(112), max(inner.Left, inner.Right-p(288)))
		l.connPicker = box(left, inner.Top, min(p(288), inner.Right-left), h)
		inner.Top = l.connPicker.Bottom + p(2)
	}
	// 查找条改为"悬浮覆盖在编辑器右上角内侧"，不再占用纵向空间、
	// 不再把 Scintilla 向下推挤（打开/关闭查找条时编辑器 Top/Height 保持 0 位移）。
	// 具体坐标在 l.editor 算出后填充（见下方），此处仅清空占位。
	if d.find.open {
		l.findBar = wapi.RECT{}
	}
	l.editor = inner
	if showResults {
		d.layoutSQLSplit(l, inner, s.editTable, splitH, resMin, edMin)
	} else if s != nil && s.resultPaneAvailable() {
		l.resultReveal = box(inner.Left, inner.Bottom-p(resultTabHeight), inner.Right-inner.Left, p(resultTabHeight))
		l.editor.Bottom = max(inner.Top, l.resultReveal.Top-p(6))
	}

	// 悬浮查找条：贴在编辑器右上角内侧（x = Right - w - 16, y = Top + 8）。
	// 绝不改变 l.editor 的 Top/Height。
	if d.find.open {
		w := min(p(360), l.editor.Right-l.editor.Left-p(32))
		if w < p(160) {
			w = l.editor.Right - l.editor.Left - p(32)
		}
		if w > 0 {
			l.findBar = box(l.editor.Right-w-p(16), l.editor.Top+p(8), w, p(34))
		}
	}
}

func (d *nativeWindow) layoutSQLSplit(l *layout, inner wapi.RECT, editTable *editTableState, splitH, resMin, edMin int32) {
	p := d.px
	avail := inner.Bottom - inner.Top
	// 结果区目标高度：默认 350 逻辑，短屏 295；比例拖动优先。
	resH := p(resultsDefaultH)
	if avail < p(560) {
		resH = p(resultsShortH)
	}
	if d.app.resultsHeightRatio > 0 {
		resH = int32(float64(avail-splitH) * d.app.resultsHeightRatio)
	}
	// 约束
	if resH < resMin {
		resH = resMin
	}
	if resH > avail-splitH-edMin {
		resH = avail - splitH - edMin
	}
	if resH < resMin {
		resH = resMin
	}
	editorH := avail - splitH - resH
	if editorH < edMin {
		editorH = edMin
		resH = avail - splitH - editorH
	}

	// 「编辑数据」标签：SQL 窗格默认紧凑（约 4 行），折叠时高度归零，
	// 结果网格自动向上撑满（不新建布局体系，仍复用上下分栏）。
	if editTable != nil {
		compact := p(editTableSQLCompactHeight)
		if editTable.binding.SQLCollapsed {
			compact = 0
		}
		if compact < editorH {
			editorH = compact
			resH = avail - splitH - editorH
			if resH < resMin {
				resH = resMin
				editorH = max32(0, avail-splitH-resH)
			}
		}
	}
	l.editor.Bottom = inner.Top + editorH
	l.splitter = wapi.RECT{Left: inner.Left, Top: l.editor.Bottom, Right: inner.Right, Bottom: l.editor.Bottom + splitH}
	l.results = wapi.RECT{Left: inner.Left, Top: l.splitter.Bottom, Right: inner.Right, Bottom: inner.Bottom}
}

// unpx 把物理像素换算回逻辑值（用于阈值判断）。
func (d *nativeWindow) unpx(value int32) int32 {
	if d.dpi == 0 {
		return value
	}
	return value * 96 / d.dpi
}
