package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

func galleryBackdropStatus(requested, actual host.Backdrop) string {
	switch actual {
	case host.BackdropMica:
		return "实际生效：云母 Mica"
	case host.BackdropAcrylic:
		return "实际生效：亚克力 Acrylic"
	case host.BackdropBlur:
		return "当前环境已降级为普通模糊"
	}
	if requested != host.BackdropNone {
		return "当前环境已自动降级为实色"
	}
	return "实际生效：默认实色"
}

func (g *gallery) preview(f *host.Frame, b gfx.Rect) {
	px, c, l, r := f.Px, f.Theme, b.Left, b.Right
	t := (b.Top+b.Bottom)/2 - px(67)
	mid := (l + r) / 2
	switch g.page {
	case buttons:
		f.Text(box(l, t, r, t+px(28)), gfx.FontBodyBold, c.Text, "组件验收", gfx.AlignLeft)
		f.Text(box(mid, t, r, t+px(28)), gfx.FontBodyBold, c.AccentText, fmt.Sprintf("已完成 %d / 5 项", g.progress), gfx.AlignRight)
		widget.Progress(f, box(l, t+px(38), r, t+px(46)), float64(g.progress)/5)
		t += px(74)
		style := widget.Primary
		if g.locked || g.progress == 5 {
			style = widget.Disabled
		}
		advanceR := box(l, t, l+px(110), t+px(36))
		widget.Button(f, f.ID(1), advance, advanceR, "继续", style)
		widget.Button(f, f.ID(2), restart, box(l+px(122), t, l+px(214), t+px(36)), "重置", 0)
		widget.CheckBox(f, f.ID(3), toggle, box(r-px(105), t, r, t+px(36)), "锁定操作", g.locked, false)
		g.toast.Tooltip(f, f.ID(1), advanceR, "每次完成一项，完成后可重置")
	case form:
		g.drawForm(f, b)
	case choice:
		f.Text(box(l, t, r, t+px(26)), gfx.FontBodyBold, c.Text, "目的地", gfx.AlignLeft)
		g.editErr = g.city.Draw(f, f.ID(1), search, box(l, t+px(34), r, t+px(70)), b)
		t += px(89)
		widget.Radio(f, f.ID(2), ascending, box(l, t, l+px(126), t+px(34)), "按拼音升序", !g.cityDesc, false)
		widget.Radio(f, f.ID(3), descending, box(l+px(140), t, l+px(273), t+px(34)), "按拼音降序", g.cityDesc, false)
	case table:
		g.drawTable(f, b)
	case textViews:
		g.drawTextPreview(f, b)
	case navigation:
		g.tabs.Draw(f, f.ID(1), box(l, t, r, t+px(32)), prevTab, nextTab)
		t += px(64)
		for _, p := range g.tabs.Pages {
			if p.Command == g.tabs.Active {
				f.Text(box(l, t, r-px(144), t+px(34)), gfx.FontBodyBold, c.Text, "当前标签   /   "+p.Label, gfx.AlignLeft)
			}
		}
		widget.Button(f, f.ID(2), resetTabs, box(r-px(118), t, r, t+px(34)), "恢复标签", 0)
	case feedback:
		t = b.Top + px(4)
		bx := l
		for _, b := range []struct {
			label string
			tone  widget.Tone
			dot   bool
		}{{"服务在线", widget.ToneSuccess, true}, {"请求中", widget.ToneAccent, false}, {"有告警", widget.ToneWarning, true}} {
			bx += widget.Badge(f, box(bx, t, bx+px(120), t+px(24)), b.label, b.tone, b.dot) + px(6)
		}
		t += px(30)
		widget.Alert(f, 0, 0, box(l, t, r, t+px(56)), "提示", "当前为离线演示，不会发出网络请求。", widget.ToneAccent)
		t += px(66)
		for i, item := range []struct {
			cmd        host.CommandID
			label, tip string
			style      widget.Style
		}{
			{notify, "成功提示", "显示正常状态消息", widget.Primary},
			{warn, "错误提示", "模拟保存出错", 0},
			{file, "选择文件", "可多选，仅展示名称和数量", 0},
			{folder, "选择目录", "仅展示所选目录名称", 0},
			{message, "确认弹窗", "选择确认或取消", 0},
			{date, "日期时间", "选择日期与时分", 0},
		} {
			x := l + px(int32(i%3)*122)
			y := t + px(int32(i/3)*44)
			rect := box(x, y, x+px(110), y+px(36))
			id := f.ID(uint64(item.cmd))
			widget.Button(f, id, item.cmd, rect, item.label, item.style)
			g.toast.Tooltip(f, id, rect, item.tip)
		}
		if r-l > px(520) {
			widget.EmptyState(f, 0, 0, box(l+px(370), t, r, t+px(80)), "暂无筛选结果", "调整条件后可重试", "")
		}
		if b.Bottom >= t+px(112) {
			f.Text(box(l, t+px(88), r, t+px(112)), gfx.FontBody, c.Muted, "悬停查看说明，点击体验反馈。", gfx.AlignLeft)
		}
		if b.Bottom-(t+px(112)) >= px(26) {
			widget.StatusBar(f, box(l, b.Bottom-px(24), r, b.Bottom), []widget.StatusItem{
				{Text: "离线模式", Tone: widget.ToneSuccess, Dot: true},
				{Text: "消息 3", Tone: widget.ToneAccent, Dot: true, Right: true},
				{Text: "v4.0", Right: true},
			})
		}
	case plots:
		g.drawPlot(f, b)
	case palette:
		t = b.Top + px(4)
		widget.Tabs(f, f.ID(1), box(l, t, r, t+px(34)), []widget.Tab{{Command: indigo, Label: "靛紫"}, {Command: blue, Label: "蓝色"}, {Command: green, Label: "绿色"}}, indigo+host.CommandID(g.accent))
		backdropCmd := backdropSolid
		if g.backdrop == host.BackdropMica {
			backdropCmd = backdropMica
		} else if g.backdrop == host.BackdropAcrylic {
			backdropCmd = backdropAcrylic
		}
		status := galleryBackdropStatus(g.backdrop, f.Backdrop())
		// Reduce gaps and swatch height together on short windows.
		roomy := b.Bottom-b.Top >= px(270)
		swatchHeight := min(px(42), max(px(16), b.Bottom-b.Top-px(186)))
		t += px(42)
		if roomy {
			t += px(14)
		}
		for i, v := range []struct {
			ink  gfx.Color
			name string
		}{{c.Accent, "Accent"}, {c.Success, "Success"}, {c.Warning, "Warning"}, {c.Danger, "Danger"}, {c.Text, "Text"}} {
			width := (r - l + px(8)) / 5
			x := l + int32(i)*width
			widget.Panel(f, box(x, t, x+width-px(8), t+swatchHeight), px(7), v.ink, v.ink)
			f.Text(box(x, t+swatchHeight+px(3), x+width-px(8), t+swatchHeight+px(28)), gfx.FontTableMono, c.Muted, v.name, gfx.AlignCenter)
		}
		t += swatchHeight + px(34)
		widget.Tabs(f, f.ID(2), box(l, t, r, t+px(34)), []widget.Tab{{Command: backdropSolid, Label: "默认实色"}, {Command: backdropMica, Label: "云母 Mica"}, {Command: backdropAcrylic, Label: "亚克力 Acrylic"}}, backdropCmd)
		t += px(42)
		f.Text(box(l, t, r, t+px(26)), gfx.FontSub, c.Muted, status, gfx.AlignLeft)
		t += px(34)
		f.Text(box(l, t, l+px(148), t+px(28)), gfx.FontBody, c.Text, fmt.Sprintf("整窗透明度：%.0f%%", g.opacitySlider.Value*100/255), gfx.AlignLeft)
		g.opacitySlider.Draw(f, f.ID(21), opacitySliderCmd, box(l+px(152), t, r, t+px(28)))
	}
}

func (g *gallery) drawForm(f *host.Frame, b gfx.Rect) {
	px, c := f.Px, f.Theme
	contentHeight := px(360)
	g.formScroll.Draw(f, f.ID(20), scrollForm, b, contentHeight, func(content, view gfx.Rect) {
		g.formView = view
		l, r, t := content.Left, content.Right, content.Top
		mid := (l + r) / 2
		field := func(id uint64, e *host.Edit, rect gfx.Rect) {
			if _, err := widget.TextFieldIn(f, f.ID(id), e, rect, view); err != nil {
				g.editErr = err
			}
		}
		nameInk, numberInk, hintInk := c.Text, c.Text, c.Muted
		hint := "允许范围   1 – 10"
		if err := g.fields[0].Err; err != nil {
			nameInk, hintInk, hint = c.Danger, c.Danger, "名称 · "+err.Error()
		} else if err := g.fields[1].Err; err != nil {
			numberInk, hintInk, hint = c.Danger, c.Danger, "数量 · "+err.Error()
		}
		f.Text(box(l, t, l+px(54), t+px(32)), gfx.FontBody, nameInk, "名称", gfx.AlignLeft)
		field(1, &g.user, box(l+px(52), t, mid-px(6), t+px(32)))
		f.Text(box(mid+px(6), t, mid+px(56), t+px(32)), gfx.FontBody, c.Text, "密码", gfx.AlignLeft)
		field(2, &g.password, box(mid+px(58), t, r, t+px(32)))
		t += px(40)
		f.Text(box(l, t, l+px(52), t+px(32)), gfx.FontBody, numberInk, "数量", gfx.AlignLeft)
		if err := g.number.Draw(f, f.ID(3), less, more, box(l+px(52), t, mid-px(6), t+px(32))); err != nil {
			g.editErr = err
		}
		f.Text(box(mid+px(6), t, r, t+px(32)), gfx.FontSub, hintInk, hint, gfx.AlignLeft)
		g.validationBottom = t + px(32) - content.Top
		t += px(40)
		f.Text(box(l, t, l+px(52), t+px(32)), gfx.FontBody, c.Text, "公司", gfx.AlignLeft)
		field(7, &g.company, box(l+px(52), t, r, t+px(32)))
		t += px(40)
		f.Text(box(l, t, l+px(52), t+px(32)), gfx.FontBody, c.Text, "联系人", gfx.AlignLeft)
		field(8, &g.contact, box(l+px(52), t, mid-px(6), t+px(32)))
		f.Text(box(mid+px(6), t, mid+px(56), t+px(32)), gfx.FontBody, c.Text, "邮箱", gfx.AlignLeft)
		field(9, &g.email, box(mid+px(58), t, r, t+px(32)))
		t += px(40)
		f.Text(box(l, t, l+px(52), t+px(32)), gfx.FontBody, c.Text, "地址", gfx.AlignLeft)
		field(10, &g.address, box(l+px(52), t, r, t+px(32)))
		t += px(40)
		f.Text(box(l, t, l+px(52), t+px(32)), gfx.FontBody, c.Text, "备注", gfx.AlignLeft)
		field(4, &g.notes, box(l+px(52), t, r, t+px(72)))
		t += px(80)
		widget.Button(f, f.ID(5), submit, box(r-px(92), t, r, t+px(32)), "校验表单", widget.Primary)
	})
}

func (g *gallery) cities() []widget.MenuItem {
	items := []widget.MenuItem{{Command: cityA, Label: "北京"}, {Command: cityB, Label: "成都"}, {Command: cityC, Label: "上海"}, {Command: cityD, Label: "深圳"}}
	if g.cityDesc {
		slices.Reverse(items)
	}
	return items
}

func (g *gallery) drawPlot(f *host.Frame, b gfx.Rect) {
	px, c := f.Px, f.Theme
	widget.CheckBox(f, f.ID(1), gap, box(b.Right-px(108), b.Top, b.Right, b.Top+px(30)), "显示断点", g.breaks, false)
	data := [...]int32{23, 37, 28, 56, 38, 40, 34, 66, 58, 82, 66, 76, 49, 61, 53, 67, 72}
	track := box(b.Left+px(6), b.Top+px(39), b.Right-px(6), b.Bottom-px(9))
	var points [len(data)]widget.PlotPoint
	marker := len(data) - 1
	hover := f.Inside && f.Pointer.X <= track.Right && f.Pointer.X >= track.Left && f.Pointer.Y >= track.Top && f.Pointer.Y < track.Bottom
	if hover && track.Right > track.Left {
		marker = int((f.Pointer.X-track.Left)*int32(len(data)-1)+(track.Right-track.Left)/2) / int(track.Right-track.Left)
	}
	for i, v := range data {
		x := track.Left + int32(i)*(track.Right-track.Left-1)/int32(len(data)-1)
		points[i].Position = gfx.Point{X: x, Y: track.Bottom - v*(track.Bottom-track.Top)/100}
	}
	points[5].Break = g.breaks
	for i := range int32(5) {
		y := track.Top + (track.Bottom-track.Top)*i/4
		f.Fill(box(track.Left, y, track.Right, y+1), c.SoftBorder)
	}
	g.plot.Draw(f, track, points[:], c.Accent, marker)
	f.Text(box(b.Left, b.Top, b.Right-px(112), b.Top+px(30)), gfx.FontBodyBold, c.AccentText, fmt.Sprintf("采样 %02d   /   %d%%", marker+1, data[marker]), gfx.AlignLeft)
}

func (g *gallery) interact(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	switch cmd {
	case showLog, showDiff:
		g.currentText = cmd
	case toggleNav:
		g.nav.Toggle()
	case logRow:
		g.log.Click(id, w.Activation().Shift)
	case diffRow:
		g.diff.Click(id, w.Activation().Shift)
	case advance:
		if !g.locked && g.progress < 5 {
			g.progress++
		}
	case restart:
		g.progress = 0
	case toggle:
		g.locked = !g.locked
	case less, more:
		if g.number.Adjust(cmd == more) {
			g.fields[1].Err = nil
		}
	case submit:
		if widget.ValidateForm(g.fields) {
			g.toast.Toast(w, "表单校验通过", false)
		} else {
			// Both validated fields and their inline explanation share the
			// first two rows. Reveal them before the requested edit takes focus.
			g.formScroll.EnsureVisible(0, g.validationBottom)
			g.toast.Toast(w, "", false)
		}
	case search:
		if !g.city.Open(w, g.cities()) {
			g.toast.Toast(w, "未找到匹配项，清空输入可查看全部", true)
		}
	case cityA, cityB, cityC, cityD:
		g.city.Choose(g.cities(), cmd)
	case ascending, descending:
		g.cityDesc = cmd == descending
	case rows:
		g.finishCell(false)
		if g.table.Header(id) == 1 {
			g.reverse = !g.reverse
			g.cols[0].Sort = -g.cols[0].Sort
			g.table.Offset = 0
			g.table.Selection.Clear()
		} else {
			a := w.Activation()
			g.table.SelectRow(id, g, total, a.Ctrl, a.Shift)
			if a.Double {
				g.beginCell(a.Point)
			}
		}
	case applyCell, cancelCell:
		g.finishCell(cmd == applyCell)
	case copyRows:
		g.Copy(w, id, rows)
	case resetTabs:
		g.resetTabs()
	case notify:
		g.toast.Toast(w, "演示任务已完成", false)
	case warn:
		g.toast.Toast(w, "模拟错误 · 保存失败", true)
	case file:
		paths, ok, err := w.ChooseFiles(host.FileDialog{Title: "选择文本文件", Filters: []host.FileFilter{{Name: "文本与脚本", Pattern: "*.txt;*.sql"}, {Name: "所有文件", Pattern: "*.*"}}})
		if err != nil {
			g.toast.Toast(w, err.Error(), true)
		} else if ok {
			g.toast.Toast(w, fmt.Sprintf("%s · 共 %d 个文件", filepath.Base(paths[0]), len(paths)), false)
		}
	case folder:
		path, ok, err := w.ChooseFolder("选择目录")
		if err != nil {
			g.toast.Toast(w, err.Error(), true)
		} else if ok {
			g.toast.Toast(w, filepath.Base(path), false)
		}
	case message:
		_, err := widget.OpenMessage(w, "确认操作", "要将按钮示例的进度重置为零吗？", []string{"取消", "确定"}, func(index int) {
			if index == 1 {
				g.progress = 0
				g.toast.Toast(w, "已重置演示进度", false)
			}
		})
		if err != nil {
			g.toast.Toast(w, err.Error(), true)
		}
	case date:
		_, err := widget.OpenDatePicker(w, time.Now(), true, func(v time.Time) {
			g.toast.Toast(w, v.Format("2006-01-02 15:04"), false)
		})
		if err != nil {
			g.toast.Toast(w, err.Error(), true)
		}
	case gap:
		g.breaks = !g.breaks
	case indigo, blue, green:
		g.accent = gfx.Accent(cmd - indigo)
		w.SetTheme(gfx.NewTheme(g.dark, g.accent))
	case backdropSolid, backdropMica, backdropAcrylic:
		kind := host.BackdropNone
		if cmd == backdropMica {
			kind = host.BackdropMica
		} else if cmd == backdropAcrylic {
			kind = host.BackdropAcrylic
		}
		g.backdrop = kind
		w.SetBackdrop(kind)
		w.SetBackdropTint(galleryBackdropTint(g.backdrop, g.dark))
	case pagerPrev, pagerNext:
		if g.pager.Handle(cmd, pagerPrev, pagerNext) {
			g.table.Offset = g.pager.Offset()
			g.table.Selected = 0
			g.table.Selection.Clear()
		}
	default:
		if g.page == navigation {
			g.tabs.Handle(cmd)
		}
	}
}
