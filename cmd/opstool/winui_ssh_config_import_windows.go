package main

// winui_ssh_config_import_windows.go：「导入 SSH Config」弹窗（modalSSHConfigImport）
// 的 WinUI 视图。布局与消息的唯一来源；解析（sshcfg.ParseFile）、预览行构建、
// 冲突/去重标记、跳板解析与一次性原子写回仍由 ssh_config_import_windows.go
// 的共用业务实现完成。测试只使用临时文件与合成数据，绝不触碰真实 SSH 配置。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	sshCfgBrowseCmd host.CommandID = iota + 1
	sshCfgParseCmd
	sshCfgOverwriteCmd
	sshCfgCancelCmd
	sshCfgImportCmd
	sshCfgEnvCmdBase // +0..3 生产/测试/开发/自定义
)

const (
	sshCfgRowCmdBase  host.CommandID = 100
	sshCfgModalWidth  int32          = 840
	sshCfgModalHeight int32          = 580
)

// sshConfigImportUIState 是导入弹窗打开期间的视图状态。业务状态仍存于
// app.ssh.configImport；路径/分组控件文本经 TrimSpace 单向镜像回业务状态。
type sshConfigImportUIState struct {
	d   *nativeWindow
	win *host.Window

	path  host.Edit
	group host.Edit

	width, height int32
	pathShell     gfx.Rect
	browseR       gfx.Rect
	parseR        gfx.Rect
	groupShell    gfx.Rect
	envLabel      gfx.Rect
	envSeg        gfx.Rect
	overwriteBox  gfx.Rect
	summary       gfx.Rect
	legend        gfx.Rect
	tableHeader   gfx.Rect
	tableBody     gfx.Rect
	errRect       gfx.Rect
	cancelRect    gfx.Rect
	importBtn     gfx.Rect
	visibleRows   int
	rowRects      []gfx.Rect
}

func (ui *sshConfigImportUIState) refresh() {
	if ui != nil && ui.win != nil {
		ui.win.Invalidate()
	}
}

// syncFromEdits 把控件文本镜像回业务状态（旧 sshConfigCommitEdits 的语义）。
func (ui *sshConfigImportUIState) syncFromEdits() {
	st := &ui.d.app.ssh.configImport
	st.path = strings.TrimSpace(ui.path.Value)
	st.group = strings.TrimSpace(ui.group.Value)
}

func (d *nativeWindow) invalidateSSHConfigModal() {
	if ui := d.modal.configUI; ui != nil {
		ui.refresh()
	}
}

// sshConfigLayout 是导入弹窗的几何真源（96 DPI 逻辑值 × px）。
type sshConfigLayout struct {
	headerH, footerH int32
	body             gfx.Rect
	pathShell        gfx.Rect
	browse           gfx.Rect
	parse            gfx.Rect
	groupShell       gfx.Rect
	envLabel         gfx.Rect
	envSeg           gfx.Rect
	overwriteBox     gfx.Rect
	summary          gfx.Rect
	legend           gfx.Rect
	tableHeader      gfx.Rect
	tableBody        gfx.Rect
	cancel           gfx.Rect
	importBtn        gfx.Rect
	errRect          gfx.Rect
}

func sshConfigLayoutFor(b gfx.Rect, px func(int32) int32) sshConfigLayout {
	var l sshConfigLayout
	l.headerH, l.footerH = px(sshConfigHeader), px(sshConfigFooter)
	bodyTop := b.Top + l.headerH
	bodyBottom := max(bodyTop, b.Bottom-l.footerH)
	l.body = dialogBox(b.Left, bodyTop, b.Right-b.Left, max(0, bodyBottom-bodyTop))
	left, right := b.Left+px(sshConfigFieldPad), b.Right-px(sshConfigFieldPad)
	labelW := px(76)
	top := l.body.Top + px(10)
	l.browse = dialogBox(right-px(76), top, px(76), px(30))
	l.pathShell = dialogBox(left+labelW, top, max(0, l.browse.Left-px(6)-(left+labelW)), px(30))
	row2 := top + px(42)
	l.groupShell = dialogBox(left+labelW, row2, px(200), px(30))
	envX := l.groupShell.Right + px(14)
	l.envLabel = dialogBox(envX, row2, px(44), px(30))
	l.envSeg = dialogBox(envX+px(44), row2, px(260), px(30))
	l.parse = dialogBox(right-px(84), row2, px(84), px(30))
	row3 := row2 + px(40)
	l.overwriteBox = dialogBox(left, row3, px(160), px(24))
	l.summary = dialogBox(left+px(172), row3, px(260), px(24))
	l.legend = dialogBox(max(l.summary.Right, right-px(230)), row3, max(0, right-max(l.summary.Right, right-px(230))), px(24))
	l.tableHeader = dialogBox(left, row3+px(30), max(0, right-left), px(24))
	footerTop := b.Bottom - l.footerH
	tableTop := l.tableHeader.Top + px(26)
	l.tableBody = dialogBox(left, tableTop, max(0, right-left), max(0, footerTop-px(8)-tableTop))
	l.importBtn = dialogBox(right-px(110), footerTop+(l.footerH-px(32))/2, px(110), px(32))
	l.cancel = dialogBox(l.importBtn.Left-px(8)-px(80), l.importBtn.Top, px(80), px(32))
	l.errRect = dialogBox(left, footerTop, max(0, l.cancel.Left-px(12)-left), l.footerH)
	return l
}

// sshConfigColumnsFor 返回表格列宽（Host/HostName/User/Port/认证/IdentityFile/ProxyJump/状态）。
func sshConfigColumnsFor(total int32, px func(int32) int32) []int32 {
	cols := []int32{px(118), px(140), px(64), px(44), px(48), px(160), px(88)}
	sum := int32(0)
	for _, w := range cols {
		sum += w
	}
	return append(cols, max(px(90), total-sum))
}

// sshConfigRowStatus 计算行状态文案与着色（与旧绘制一致）。
func (ui *sshConfigImportUIState) sshConfigRowStatus(f *host.Frame, row sshConfigImportRow) (string, gfx.Color) {
	c := f.Theme
	st := &ui.d.app.ssh.configImport
	if !row.include {
		return "跳过", c.Muted
	}
	if row.conflict != "" {
		if st.overwrite && row.conflict == "name" {
			if idx := sshConfigExistingNameIndex(ui.d.app.ssh.hosts, row.name); idx >= 0 {
				old := ui.d.app.ssh.hosts[idx]
				var changes []string
				if old.host != row.hostName {
					changes = append(changes, "地址")
				}
				if old.user != row.user {
					changes = append(changes, "用户")
				}
				if old.port != row.port {
					changes = append(changes, "端口")
				}
				if old.env != st.env {
					changes = append(changes, "环境")
				}
				if len(changes) > 0 {
					return "改" + strings.Join(changes, "/"), c.Warning
				}
			}
		}
		return "已存在", c.Warning
	}
	return "将导入", c.Muted
}

// Draw 渲染导入弹窗：路径/分组/环境行、覆盖开关、预览表与固定页脚。
func (ui *sshConfigImportUIState) Draw(f *host.Frame) {
	if ui == nil || ui.d == nil {
		return
	}
	b, px, c := f.Bounds, f.Px, f.Theme
	st := &ui.d.app.ssh.configImport
	ui.syncFromEdits()
	ui.width, ui.height = b.Right-b.Left, b.Bottom-b.Top
	l := sshConfigLayoutFor(b, px)
	ui.pathShell, ui.browseR, ui.parseR = l.pathShell, l.browse, l.parse
	ui.groupShell, ui.envLabel, ui.envSeg = l.groupShell, l.envLabel, l.envSeg
	ui.overwriteBox, ui.summary, ui.legend = l.overwriteBox, l.summary, l.legend
	ui.tableHeader, ui.tableBody = l.tableHeader, l.tableBody
	ui.errRect, ui.cancelRect, ui.importBtn = l.errRect, l.cancel, l.importBtn

	f.Fill(b, c.CardSurface)
	f.Text(dialogBox(px(20), b.Top+px(18), max(1, b.Right-px(92)), px(30)), gfx.FontBodyBold, c.Text, "导入 SSH Config", gfx.AlignLeft)
	f.Fill(dialogBox(px(18), b.Top+l.headerH-px(1), max(0, b.Right-px(36)), 1), c.Border)

	// 路径行：标签 + 输入框 + 浏览
	f.Text(dialogBox(px(20), l.pathShell.Top, px(66), px(30)), gfx.FontSub, c.Muted, "配置文件", gfx.AlignLeft)
	if _, err := widget.TextField(f, f.ID(21), &ui.path, l.pathShell); err != nil {
		return
	}
	dialogButton(f, sshCfgBrowseCmd, l.browse, "浏览…", 0)

	// 分组 / 环境 / 解析预览
	f.Text(dialogBox(px(20), l.groupShell.Top, px(66), px(30)), gfx.FontSub, c.Muted, "导入分组", gfx.AlignLeft)
	if _, err := widget.TextField(f, f.ID(22), &ui.group, l.groupShell); err != nil {
		return
	}
	f.Text(l.envLabel, gfx.FontSub, c.Muted, "环境", gfx.AlignLeft)
	widget.ButtonGroup(f, f.ID(23), l.envSeg, []widget.Tab{
		{Command: sshCfgEnvCmdBase, Label: "生产"},
		{Command: sshCfgEnvCmdBase + 1, Label: "测试"},
		{Command: sshCfgEnvCmdBase + 2, Label: "开发"},
		{Command: sshCfgEnvCmdBase + 3, Label: "自定义"},
	}, sshCfgEnvCmdBase+host.CommandID(envSegmentIndex(st.env)))
	dialogButton(f, sshCfgParseCmd, l.parse, "解析预览", 0)

	// 覆盖开关 + 摘要 + 图例
	check := dialogBox(l.overwriteBox.Left, l.overwriteBox.Top+px(4), px(15), px(15))
	boxFill, boxEdge := c.Search, c.BorderStrong
	if st.overwrite {
		boxFill, boxEdge = c.Accent, c.Accent
	}
	widget.Panel(f, check, px(4), boxEdge, boxFill)
	if st.overwrite {
		f.Raster.Glyph(f.DC, check, gfx.GlyphCheck, c.PrimaryText)
	}
	f.Text(dialogBox(check.Right+px(8), l.overwriteBox.Top, max(1, l.overwriteBox.Right-check.Right-px(8)), px(24)),
		gfx.FontSub, c.Text, "覆盖已存在主机", gfx.AlignLeft)
	f.Hit(f.ID(24), sshCfgOverwriteCmd, l.overwriteBox)
	f.Cursor(l.overwriteBox, host.CursorHand)
	// Reuse counts computed on parse/selection changes. Apply rebuilds the authoritative plan.
	f.Text(l.summary, gfx.FontSub, c.Muted,
		fmt.Sprintf("解析 %d 项 · 将导入 %d 台", len(st.rows), st.previewImported), gfx.AlignLeft)
	legend := []struct {
		Label string
		Color gfx.Color
	}{
		{"生产", c.Danger},
		{"测试", c.Accent},
		{"开发", c.Success},
		{"自定义", c.Muted},
	}
	x := l.legend.Right
	for i := len(legend) - 1; i >= 0; i-- {
		w := px(52)
		x -= w
		f.Raster.Circle(f.DC, gfx.Point{X: x + px(7), Y: (l.legend.Top + l.legend.Bottom) / 2}, max(1, px(4)), legend[i].Color, 0)
		f.Text(dialogBox(x+px(14), l.legend.Top, w-px(14), px(24)), gfx.FontSub, c.Muted, legend[i].Label, gfx.AlignLeft)
	}

	// 表头
	cols := sshConfigColumnsFor(l.tableHeader.Right-l.tableHeader.Left, px)
	headers := []string{"Host", "HostName", "User", "Port", "认证", "IdentityFile", "ProxyJump", "状态"}
	f.Fill(l.tableHeader, c.Panel)
	hx := l.tableHeader.Left
	for i, head := range headers {
		f.Text(dialogBox(hx+px(4), l.tableHeader.Top, max(1, cols[i]-px(8)), l.tableHeader.Bottom-l.tableHeader.Top),
			gfx.FontSub, c.Muted, head, gfx.AlignLeft)
		hx += cols[i]
	}

	// 行（仅视口内；滚轮步进 3 行，边界在绘制时收敛）
	rowH := px(sshConfigRowH)
	visible := 0
	if rowH > 0 && l.tableBody.Bottom > l.tableBody.Top {
		visible = int((l.tableBody.Bottom - l.tableBody.Top) / rowH)
	}
	ui.visibleRows = visible
	ui.rowRects = ui.rowRects[:0]
	maxScroll := max(0, len(st.rows)-visible)
	st.scroll = max(0, min(st.scroll, maxScroll))
	f.WithClip(l.tableBody, func() {
		for i := st.scroll; i < len(st.rows); i++ {
			y := l.tableBody.Top + int32(i-st.scroll)*rowH
			if y+rowH > l.tableBody.Bottom {
				break
			}
			row := st.rows[i]
			rect := dialogBox(l.tableBody.Left, y, max(0, l.tableBody.Right-l.tableBody.Left), rowH)
			if (i-st.scroll)%2 == 1 {
				f.Fill(rect, c.Panel)
			}
			boxRect := dialogBox(rect.Left+px(4), rect.Top+(rowH-px(14))/2, px(14), px(14))
			cbFill, cbEdge := c.Search, c.BorderStrong
			if row.include {
				cbFill, cbEdge = c.Accent, c.Accent
			}
			widget.Panel(f, boxRect, px(3), cbEdge, cbFill)
			if row.include {
				f.Raster.Glyph(f.DC, boxRect, gfx.GlyphCheck, c.PrimaryText)
			}
			auth := "密码"
			if row.authKind == sshAuthKey {
				auth = "私钥"
			}
			status, statusInk := ui.sshConfigRowStatus(f, row)
			values := []string{row.name, row.hostName, row.user, row.port, auth, row.keyPath, row.proxyJump, status}
			cx := rect.Left
			for ci, value := range values {
				textX, textW := cx+px(4), max(1, cols[ci]-px(8))
				if ci == 0 {
					textX, textW = cx+px(22), max(1, cols[ci]-px(26))
				}
				ink := c.Text
				if ci == 7 {
					ink = statusInk
				}
				f.Text(dialogBox(textX, rect.Top, textW, rowH), gfx.FontSub, ink, truncateStr(value, 40), gfx.AlignLeft)
				cx += cols[ci]
			}
			if row.conflict != "duplicate" {
				f.Hit(f.ID(uint64(300+i)), sshCfgRowCmdBase+host.CommandID(i), rect)
				f.Cursor(rect, host.CursorHand)
			}
			ui.rowRects = append(ui.rowRects, rect)
		}
	})

	// 底部：错误/摘要 + 取消/导入
	f.Fill(dialogBox(b.Left, b.Bottom-l.footerH, b.Right-b.Left, 1), c.Border)
	if st.err != "" {
		f.Text(l.errRect, gfx.FontSub, c.Danger, st.err, gfx.AlignLeft)
	} else {
		note := ""
		if len(st.skipped) > 0 {
			note += fmt.Sprintf("通配符跳过 %d 项", len(st.skipped))
		}
		if len(st.warnings) > 0 {
			if note != "" {
				note += " · "
			}
			note += fmt.Sprintf("警告 %d 条", len(st.warnings))
		}
		if st.previewSkipped > 0 {
			if note != "" {
				note += " · "
			}
			note += fmt.Sprintf("跳过 %d 项", st.previewSkipped)
		}
		if note != "" {
			f.Text(l.errRect, gfx.FontSub, c.Muted, note, gfx.AlignLeft)
		}
	}
	dialogButton(f, sshCfgCancelCmd, l.cancel, "取消", 0)
	label := "导入"
	if st.previewImported > 0 {
		label = fmt.Sprintf("导入 %d 台", st.previewImported)
	}
	style := widget.Primary
	if st.previewImported == 0 {
		style = widget.Disabled
	}
	dialogButton(f, sshCfgImportCmd, l.importBtn, label, style)
}

// Activate 分派浏览/解析/覆盖/环境/行勾选/取消/导入命令。
func (ui *sshConfigImportUIState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d := ui.d
	if d == nil || d.modal.configUI != ui {
		return
	}
	st := &d.app.ssh.configImport
	switch {
	case cmd == sshCfgCancelCmd:
		d.closeModal()
	case cmd == sshCfgImportCmd:
		ui.syncFromEdits()
		if !st.parsed || st.parsedPath != st.path {
			if d.sshConfigLoadPreview(st.path) {
				st.err = "预览已更新，请核对后再次点击导入"
			}
			ui.refresh()
			return
		}
		d.sshConfigConfirmImport()
	case cmd == sshCfgBrowseCmd:
		ui.browse()
	case cmd == sshCfgParseCmd:
		ui.syncFromEdits()
		d.sshConfigLoadPreview(st.path)
		ui.refresh()
	case cmd == sshCfgOverwriteCmd:
		ui.syncFromEdits()
		st.overwrite = !st.overwrite
		d.sshConfigRefreshJumps()
		ui.refresh()
	case cmd >= sshCfgEnvCmdBase && cmd < sshCfgEnvCmdBase+4:
		ui.syncFromEdits()
		st.env = envSegmentValue(int(cmd - sshCfgEnvCmdBase))
		st.envSet = true
		ui.refresh()
	case cmd >= sshCfgRowCmdBase && int(cmd-sshCfgRowCmdBase) < len(st.rows):
		idx := int(cmd - sshCfgRowCmdBase)
		if st.rows[idx].conflict == "duplicate" {
			return
		}
		ui.syncFromEdits()
		st.rows[idx].include = !st.rows[idx].include
		d.sshConfigRefreshJumps()
		ui.refresh()
	}
}

// Wheel 滚轮翻动预览表（步进 3 行，边界由 Draw 收敛）。
func (ui *sshConfigImportUIState) Wheel(_ gfx.Point, delta int) {
	st := &ui.d.app.ssh.configImport
	step := 3
	if delta > 0 {
		step = -3
	}
	st.scroll += step
	ui.refresh()
}

// browse 通过系统文件选择框更换配置文件（与旧入口同语义）。
func (ui *sshConfigImportUIState) browse() {
	d := ui.d
	st := &d.app.ssh.configImport
	ui.syncFromEdits()
	dir := ""
	if st.path != "" {
		dir = filepath.Dir(st.path)
	} else {
		dir = sshKeyInitialDir()
	}
	path, ok := pickSSHConfigFile(apiNetworkOwnedHWND(d), dir)
	if !ok || path == "" || d.modal.configUI != ui {
		return
	}
	st.path = path
	ui.path.Value = path
	d.sshConfigLoadPreview(path)
	ui.refresh()
}

// openSSHConfigImport 打开「导入 SSH Config」预览弹窗。
// 关闭统一走 openWinUIModal 销毁回调：清空预览状态（与旧 closeModal 一致）。
func (d *nativeWindow) openSSHConfigImport() {
	d.closeModal()
	st := &d.app.ssh.configImport
	*st = sshConfigImportState{
		open: true, path: sshConfigDefaultPath(), env: envTest, envSet: true,
	}
	if info, err := os.Stat(st.path); err == nil && !info.IsDir() {
		d.sshConfigLoadPreview(st.path)
	} else {
		st.err = "未找到 SSH Config 文件，请选择路径后解析"
	}
	if !d.hasModalOwner() || d.app == nil {
		d.invalidate()
		return
	}
	ui := &sshConfigImportUIState{d: d}
	ui.path = host.Edit{Value: st.path, Placeholder: "SSH Config 文件路径", Submit: sshCfgParseCmd}
	ui.group = host.Edit{Value: st.group, Placeholder: "未分组（可输入新分组）"}
	ui.path.RequestFocus()
	if !d.openWinUIModal(modalSSHConfigImport, "导入 SSH Config", sshCfgModalWidth, sshCfgModalHeight, ui, func() {
		if d.app != nil {
			d.app.ssh.configImport = sshConfigImportState{}
		}
	}) {
		return
	}
	d.modal.configUI = ui
	ui.win = d.modal.winuiWin
}
