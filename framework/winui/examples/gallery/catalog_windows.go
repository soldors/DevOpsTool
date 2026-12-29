package main

import "github.com/soldors/winui/host"

type example struct {
	cmd                    host.CommandID
	label, api, hint, code string
}

// Each snippet is a fragment of a Draw or Activate method. IDs, rectangles
// and persistent state are supplied by the surrounding view.
var catalog = [...]example{
	{buttons, "按钮与进度", "Button  /  Progress", "点击主按钮推进任务，勾选锁定可体验禁用状态。", `widget.Button(f, f.ID(1), advance, r,
    "继续", widget.Primary)
widget.Progress(f, track, float64(step)/5)
widget.CheckBox(f, f.ID(2), toggle, check,
    "锁定操作", locked, false)`},
	{form, "表单输入", "Edit  /  ValidateForm", "名称为必填项，数量范围为 1 到 10。请输入演示文本，内容只保留在本窗口。", `g.user = host.Edit{Submit: submit}
g.password = host.Edit{Password: true}
g.notes = host.Edit{Multiline: true}
name := widget.Field{Edit: &g.user, Required: true}
widget.ValidateForm([]widget.Field{name})`},
	{choice, "搜索与选择", "ComboBox  /  Radio", "输入城市名称的一部分，按回车或点箭头筛选。切换排序后再打开菜单。", `// Draw
g.city.Draw(f, f.ID(1), search, r, f.Bounds)
// Activate
if cmd == search { g.city.Open(w, items) }
g.city.Choose(items, cmd)`},
	{table, "虚拟表格", "Table  /  RowSelection", "双击城市编辑，回车保存，Esc 取消。Ctrl 多选，Shift 连选，Ctrl+C 复制。", `// 在初始化时创建选择状态
g.table.Selection = &widget.RowSelection{}
// Draw 按需获取可见行
g.table.Draw(f, f.ID(1), rows, r,
    g.cols, 1_000_000, g)`},
	{navigation, "标签导航", "TabBar", "概览为固定标签。切换或关闭其他标签后，可恢复默认布局。", `g.tabs.Pages = []widget.PageTab{
    {Command: home, Label: "概览"},
    {Command: inbox, Label: "收件箱",
        Close: closeInbox},
}`},
	{feedback, "消息与选窗", "Feedback  /  FileDialog", "悬停按钮查看提示。可多选文件，仅显示名称和数量，不读取内容。", `paths, ok, err := w.ChooseFiles(host.FileDialog{
    Title: "选择文本文件",
    Filters: []host.FileFilter{
      {Name: "脚本", Pattern: "*.txt;*.sql"},
    }})`},
	{plots, "趋势图", "Plot  /  PlotPoint", "移动指针查看采样值，切换断点可观察缺失数据的显示效果。", `// points 使用客户区物理像素
points[5].Break = true
g.plot.Draw(f, r, points, f.Theme.Accent, marker)
// marker 传 -1 可关闭标记`},
	{palette, "主题色板", "Theme  /  Backdrop", "选择强调色会立即更新整个窗口。下方可切换系统毛玻璃材质并查看实际生效状态。", `// Activate
w.SetTheme(gfx.NewTheme(g.dark, gfx.Green))
w.SetBackdrop(host.BackdropMica)
f.Fill(r, f.Theme.CardSurface)
f.Text(r, gfx.FontBody, f.Theme.Text,
    "正文", gfx.AlignLeft)`},
	{textViews, "日志与差异", "LogView  /  DiffView", "点击选择一行，按住 Shift 连选，Ctrl+C 复制。拖动右侧滑块浏览更多记录。", `// Draw
g.log.Draw(f, f.ID(1), logRow, r, source)
// Drag
if g.log.IsScrollBar(id) {
    return g.log.Drag(point.Y, start)
}
return false`},
}
