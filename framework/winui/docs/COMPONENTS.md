# WinUI 组件场景手册

本文按业务场景索引常用公开入口，面向首次使用者与业务 Agent。完整声明见[公开声明](REFERENCE.md)，接入步骤见[API 指南](API.md)与[快速入门](QUICKSTART.md)，可运行实现见 `examples/` 与 `uitest/`。框架未正式公开发行；业务项目只导入 `github.com/soldors/winui/gfx`、`host`、`widget`（以及标准库自有包），不导入 `internal/win32`、`uitest`。

## 1. 窗口、生命周期与主题切换

- **公开符号**：`host.Run`、`host.App.Open`、`host.Options`、`host.View`、`host.Frame`、`host.Window`、`host.Window.Post`、`host.Window.Done`、`host.Window.Close`、`host.Window.Invalidate`、`host.Window.SetTheme`、`host.Window.Snapshot`、`host.Window.OpenModal`、`host.Window.OpenOverlay`、`host.RunChecks`、`gfx.DefaultTheme`、`gfx.NewTheme`。
- **最小用法**：`host.Run` 回调内 `a.Open(host.Options{Title,Width,Height,MinWidth,MinHeight,Theme}, view)`；`Draw` 只记录本帧，`Activate`/`Key`/`Drag` 改状态后 `w.Invalidate()`。`Window.Post` 从后台投递到 UI 线程，队列满或窗口关闭返回 `false`；关闭后未执行回调丢弃。
- **状态归属**：所有窗口状态放在实现 `host.View` 的视图实例；每次窗口单独一份实例，不共享跨窗口可变全局状态。`Frame`、DC、字体、光栅只在当前 `Draw` 借用；不要把 `Frame` 保存到后台或下一帧。
- **常见错误**：在 `Draw` 中调用 `Close`/`OpenModal`/文件选窗或修改非 UI 线程窗口状态；在 `Post` 中等待另一条依赖 `Post` 的任务造成死锁；用 `Window.Close()` 代替用户关闭来期待 `CloseView` 被调用（程序化关闭绕过 `CloseView`）。
- **真实限制**：`host.Run` 锁定 UI 线程，不可在回调内再启动嵌套消息循环；`OpenModal` 只禁用所属窗口，不是独立消息泵；`RunChecks` 的隔离桌面不是交互输入桌面，不验证真实前台/输入法候选窗。参考 [README 的窗口生命周期](../README.md#一次窗口的生命周期)、[monitor](../examples/monitor/main_windows.go) 与 [templates/main_windows.go.tmpl](../templates/main_windows.go.tmpl)。

## 2. 主题、字体、DPI 与资源回收

- **公开符号**：`gfx.Theme`、`gfx.DefaultTheme(dark)`、`gfx.NewTheme(dark, accent)`、`gfx.RGB`、`gfx.Mix`、`gfx.FontSet`、`gfx.NewFontSet`、`gfx.FontRole`、`gfx.FontBody`/`FontBodyBold`/`FontSub`/`FontMono`/`FontTable`、`Font.MeasureText`、`Font.WrappedHeight`、`FontSet.Face`、`FontSet.Close`、`gfx.Raster`、`Frame.Px`、`Window.SetTheme`、`Window.Snapshot`。
- **最小用法**：`f.Fill(f.Bounds, f.Theme.PageCanvas)`；尺寸写 96 DPI 逻辑值并用 `f.Px` 换算一次；字体只用 400/700 字重和主题语义色（`Text`/`Muted`/`Accent`/`Danger` 等）。窗口切换主题会重建本窗字体/缓存，下一次 `Draw` 读取 `f.Theme`。`Window.Snapshot` 返回本窗客户区 RGBA 副本，只在绘制回调外调用。
- **状态归属**：主题由窗口 `SetTheme` 持有；视图保存主题开关/配置值，不缓存旧 `gfx.Theme` 跨帧使用。每个窗口各自持有字体、`Raster`、`IconCache`；独立创建的 `gfx.Surface`/`Font`/`Image` 由创建者释放，宿主借出的不用单独关闭。
- **常见错误**：把 `Layout` 的物理矩区再做 `f.Px`；业务代码写裸十六进制/RGB 颜色或 500/600 字重；在非 UI 线程释放 GDI 对象；全局缓存字体/位图。96/144/192 DPI 与浅深主题都要从 `f.Px`/`f.Theme` 取值。
- **真实限制**：`RunChecks` 中用合成 DPI 消息验证 96–192 DPI；真实多显示器跨 DPI 拖动与 RDP 字体回退需交互会话实机复核。详见 [UI 规范](UI_DESIGN_SPEC.md)、[hello](../examples/hello/main_windows.go) 与 [gallery](../examples/gallery)。

## 3. P35 通用布局（Arranger / Split）

- **公开符号**：`widget.Arranger`、`widget.Padding`、`widget.CellSpec{Min,Max,Grow,MinY,MaxY,GrowY,Align,VAlign}`、`Arranger.Row`、`Arranger.Column`、`Arranger.Grid`、`Arranger.Stack`、`Arranger.SplitPane`、`widget.Split`、`widget.Layout`、`widget.Track`、`widget.StackTop`/`StackBottom` 等。
- **最小用法**：视图持有零值 `widget.Arranger`、`widget.Split` 和复用 `[]gfx.Rect`；每帧 `v.dst = v.arr.Column(f, f.Bounds, v.dst[:0], pad, gap, specs)`，再把返回矩形同时用于绘制、`Hit`、`TextFieldIn`/`Edit` 与命中；分隔条用 `SplitPane` 并把 `DragView.Drag` 转发给 `s.Drag(pt, start)`。完整可编译示例见 [examples/layout/main_windows.go](../examples/layout/main_windows.go)，专题见 [LAYOUT.md](LAYOUT.md)；生成的 Workbench 模板也使用 `Arranger.Column`/`Row`/`SplitPane`。
- **状态归属**：`Arranger`/`Split` 每视图一份，不能跨窗口共享 `Arranger` 暂存；输入 `CellSpec`/`Padding` 用逻辑像素，返回矩形是物理像素；输出切片 `dst` 归调用方。
- **常见错误**：在 `Layout` 的 `Track.Min`/`gap` 已做 `f.Px` 后又传物理值（它们本身按 96 DPI 逻辑值处理）；在 `Draw` 重新创建 `Arranger` 导致稳态分配；忘记处理 `DragView` 的 `cmd` 导致拖动吞掉点击；窄窗下只缩内容不缩间距。空父矩形应返回零矩形，不能沿用旧坐标。
- **真实限制**：`Stack` 只给几何，命中优先级由登记顺序决定（后登记命中优先）；`SplitPane` 不提供键盘拖分隔，需另设按钮/命令；`Split.Drag` 跨屏/捕获丢失后可能没有结束回调，捕获丢失后应停止拖动状态。P35 保证稳态 `Row`/`Column` 零分配，不表示任意嵌套 `Grid`/动态闭合操作零分配。

## 4. 表单、原生 Edit 与中文 IME

- **公开符号**：`widget.TextField`、`widget.TextFieldIn`、`widget.CheckBox`、`widget.Radio`、`widget.Switch`、`widget.Select`、`widget.Button`、`widget.Progress`、`widget.Slider`、`widget.NumberEdit`、`widget.ComboBox`、`widget.SearchBox`、`widget.PathField`、`widget.TagInput`、`widget.MultiSelect`、`widget.KeyValueEditor`、`widget.DateRangeField`、`widget.ValidateForm`、`widget.NumberRange`、`host.Edit`、`host.Window.IMECandidateBounds`、`Frame.Edit`、`Frame.FocusedEditID`。
- **最小用法**：视图持有 `query host.Edit`；每帧传同一指针 `widget.TextField(f, id, &v.query, r)`（滚动/裁剪用 `TextFieldIn(..., viewport)`）并检查返回错误；`Edit{Placeholder, Submit, Cancel, Tab, Navigate, ReadOnly, Monospace, Multiline, Password}` 控制行为，`Enter`/`Esc`/`Tab` 只在非组合态触发命令；`ValidateForm` 在提交时聚焦首个无效字段。示例见 [controls](../examples/controls/main_windows.go)、[monitor](../examples/monitor/process_view_windows.go)、[P29 工作流](TABLE_WORKFLOW.md) 与 [gallery](../examples/gallery)。
- **状态归属**：`host.Edit` 必须长期保存在视图结构体，不按帧复制/换指针；`Password` 只遮罩显示，`Value` 仍是明文，禁止写日志或持久化。输入法组合中的临时文本不发布到 `Value`，组合提交后读取；`Frame.FocusedEditID()` 返回原生输入框当前焦点 ID（可定位虚拟列表活动行）。
- **常见错误**：单行框开 `Multiline` 或 `Password` 与 `Submit` 混用；在 `Draw` 中直接读取预编辑字符串当已提交；每帧 `new(host.Edit)` 导致输入法/撤销历史丢失；用 `TextField` 包裹滚动内容导致命中/裁剪错位。焦点消息后立即滚动时用 `FocusedEditID` 和同一 `TextFieldIn` 视口保留组合文字。
- **真实限制**：单行与多行（`Multiline`）输入框共享原生 EDIT 行为，多行内容以 CRLF 保存且不能与 `Submit`/`Password` 混用；真实 IME 候选窗位置、前台输入法和剪贴板重定向需交互会话手工复核；自动化只能合成消息与隔离桌面测试。原生 EDIT 的 UIA 由系统暴露，不用自绘语义重复发布；`Password` 不能防止内存 dump。详见 [ACCESSIBILITY.md](ACCESSIBILITY.md) 与 [examples/accessibility](../examples/accessibility/main_windows.go)。

## 5. 键盘、焦点与 P36 无障碍/高对比度

- **公开符号**：`host.KeyEvent`、`host.KeyView`、`host.KeyDownView`、`host.CloseView`、`host.DragView`、`host.DragPressView`、`host.ShortcutBinding`、`host.ShortcutCombo`、`host.ShortcutStatement`/`ShortcutTable`、`host.ShortcutConflictError`、`Window.RegisterShortcut`、`Window.DispatchShortcut`、`Window.MoveFocus`、`host.FocusNext`/`FocusPrevious`/`FocusLeft`/`FocusRight`/`FocusUp`/`FocusDown`、`host.AccessibilityView`、`host.AccessibilityTreeView`、`host.AccessibilitySnapshot`、`widget.Table.AccessibilityTreeNodes`、`widget.HighContrastFocusFrame`、`Window.EnableHighContrast`、`Window.SetHighContrastQueryFunc`、`gfx.HighContrastTheme`、`gfx.ContrastRatio`。
- **最小用法**：`View.Key` 处理未消费按键并返回是否消费；Tab/Shift+Tab 与方向键由宿主按当帧已登记命中导航，Enter/Space 激活聚焦控件；注册窗口级 `host.ShortcutBinding{Scope:host.ShortcutScopeWindow, Combo:host.ShortcutCombo{Key:host.ShortcutLetter('f'),Ctrl:true}, Target:id, Command:cmd, Label:"搜索"}`，收到冲突时用 `errors.As` 处理 `*host.ShortcutConflictError`。`AccessibilityTreeView` 仅在需要自绘子树时启用，节点 Rect 用当帧物理像素和安全显式标签；表格调用 `table.AccessibilityTreeNodes(...)` 只读可见行/列，不调用 `CellText`。高对比度默认不跟踪系统；显式 `w.EnableHighContrast(fallback)` 或 `SetHighContrastQueryFunc` 后使用 `gfx.HighContrastTheme`/`HighContrastFocusFrame`。
- **状态归属**：快捷键表属于窗口，`ShortcutLetter` 组合规范化；同一窗口区分 Window/Overlay/Modal 作用域，浮层打开时只派发 Overlay 作用域。输入法组合优先于 Esc/Enter；焦点在原生 Edit 时不要抢键。无障碍树节点每帧在 `Draw` 末尾重建并只保留安全标签；不把业务正文/密码/路径/剪贴板内容写入 `Name`。
- **常见错误**：给 `KeyView` 返回 `true` 却不改状态或重绘；在 `Draw` 里改焦点/打开浮层；注册重复且不同 Target/Command 的同一组合；把 `Tab` 当普通字符结果导致原生 Edit 失灵；自绘按钮只画外观不登记 `f.Hit` 导致 Tab/读屏无节点。方向键后宿主仅当 `Key` 返回 `false` 时回退 `MoveFocus`，列表应消费自己需要的导航键。
- **真实限制**：无障碍/高对比度自动测试只验证隔离桌面与进程内快照，不代替真实屏幕阅读器/系统高对比度主题的交互复核；原生 EDIT 不在自定义 Fragment 子树重复发布；`Table.AccessibilityTreeNodes` 只反映上一帧可见视口和排序/筛选结果，未重绘前不保证新索引；跨进程 UIA 客户端与真实 IME 候选窗需手工复核。详见 [ACCESSIBILITY.md](ACCESSIBILITY.md)、[examples/accessibility](../examples/accessibility/main_windows.go) 与 [P36 示例](../examples/accessibility/main_windows_test.go)。

## 6. 菜单、浮层、模态与文件选择

- **公开符号**：`widget.OpenMenu`、`widget.OpenContextMenu`、`widget.OpenMessage`、`widget.OpenDatePicker`、`widget.OpenDateRangePicker`、`widget.OpenPopover`、`widget.Drawer`、`widget.CommandPalette`、`widget.Feedback`、`host.ContextView`、`Host.Window.ChooseFile`/`ChooseFiles`/`ChooseFolder`、`host.FileDialog`、`host.FileFilter`、`host.OpenOwnedModal`、`widget.Modal` 相关控件（见 [REFERENCE](REFERENCE.md)）。
- **最小用法**：按钮 `Activate` 中调用 `widget.OpenMenu(w, id, items)`；右键实现 `host.ContextView`，把 `host.OpenContextMenu(w,id,pt,items)` 用于已换算物理客户区坐标。保存/打开文件在 `UI 线程交互命令` 中调用 `w.ChooseFile(host.FileDialog{Save:true,DefaultExt:".csv",Filters:...})`，先检查 `err` 再判断 `ok`；`OpenMessage`/`OpenDatePicker` 仅确认时回调；`Feedback` 在视图持有、末尾调用 `Draw`，`Toast` 显示短暂结果。示例见 [controls/note_windows.go](../examples/controls/note_windows.go)、[monitor/settings_windows.go](../examples/monitor/settings_windows.go) 与 [examples/gallery](../examples/gallery)。
- **状态归属**：浮层/模态由 `host.Window` 管理，同一窗口同时只一个浮层；菜单项切片在打开时复制，调用方仍负责业务状态；模态确认/取消结果只在确认时应用到所属视图。`Drawer`/`CommandPalette` 必须作为 `Draw` 末尾顶层客户端图层，不使用 `OpenOverlay`（无法挂原生 Edit）。
- **常见错误**：在 `Draw` 中调用文件选窗/打开模态；菜单命令号为 0 或重复；`OpenPopover` 内容里挂原生 `TextField`；把文件对话框取消当错误；未处理 `ChooseFiles` 的 32768 UTF-16 总长错误；保存时设置 `NoOverwritePrompt:true` 后自己又覆盖已有目标。测试禁止真实系统选窗/Escape 交互。
- **真实限制**：系统文件对话框、覆盖确认、Unicode 路径与 RDP 剪贴板延迟需交互会话实机验证；自动化只测过协议与隔离行为。模态/浮层打开时主窗体滚动与原生子窗可能被裁剪或暂停，不能假设底层控件仍可操作。详见 [API 指南的输入、菜单与文件选窗](API.md) 与 [WINDOW_STATE.md](WINDOW_STATE.md)。

## 7. 表格、选区、虚拟化与批量编辑

- **公开符号**：`widget.Table`、`widget.TableRows`、`widget.Column`、`widget.RowSelection`、`widget.CellSelection`、`widget.CellEditor`、`widget.CellTarget`、`widget.CellExport`、`widget.TableView`、`widget.PageLoader`、`widget.TableAccessibilityLabels`、`Table.Layout`/`TableLayout`、`ColumnFilterSet`、`ParseTableTSV`、`TableBatchEditor`、`TableHistory`、`ListRange`。
- **最小用法**：实现 `TableRows{RowKey(index) uint64, CellText(index,column) string}`，行/列键稳定非零；调用 `t.Draw(f,id,cmd,rect,cols,total,src)`，`Activate` 中先处理表头/分隔线，再 `t.SelectRow(id,src,total,a.Ctrl,a.Shift)` 或 `t.Row(id)`；大表设置 `TableView`/`TreeTable` 并每帧只传视口页；需要矩形选区时赋值 `table.CellSelection=&cells` 并在排序/筛选/翻页/列变化后 `cells.Revalidate(src,total,cols)`；后台导出用 `CellExport.Start(...)` 并通过 `Progress`/`Done` 回 UI；批量粘贴/填值/撤销见 [TABLE_WORKFLOW.md](TABLE_WORKFLOW.md) 与 [examples/controls/p29_windows.go](../examples/controls/p29_windows.go)。
- **状态归属**：`Table` 只持有当前帧可见命中、列几何和滚动/尺寸状态；数据、筛选结果、排序和列宽保存在视图；`RowSelection`/`CellSelection`/`CellEditor`/`TableHistory` 每表一份，换源/关闭时清理；导出 `src` 必须在后台读取期间不可变或并发安全，UI 线程不等待后台导出。
- **常见错误**：用行号当 `RowKey`（排序/筛选后错选）；在 `Draw` 中调用 `CellText` 之外扫描全量、重建 `TableView` 索引；忘记 `Resize`/`DragCells`/`Revert` 的命令匹配；后台线程读 `Frame`/可变视图/列切片；导出失败/取消后不清理临时文件；盲目扩大 `CellSelection` 缓冲（它是单个矩形，不是多矩形）。`Table.TSV` 与 `CellSelection.Write` 只含传入数据源/当前非隐藏列，不代表全库导出。
- **真实限制**：`RowSelection` 的 Shift 大范围选择和 `TableView` 索引随数据规模增长，超大选择需界；`Table` 不自动为远程数据库翻页，`PageLoader` 只负责最新请求交付；`Table.AccessibilityTreeNodes` 只读上一帧可见行；排序/过滤/批量编辑的业务校验由数据源负责，框架不保证任意并发修改的隔离。详见 [TABLE_WORKFLOW.md](TABLE_WORKFLOW.md) 与 [API 的表格章节](API.md)。

## 8. 文本、日志、比对与长内容

- **公开符号**：`widget.TextView`、`widget.LogView`、`widget.DiffView`、`widget.ComputeDiff`、`widget.LogSource`、`widget.BoundedLogSource`、`widget.LogEntry`、`widget.DiffLine`、`widget.TextRangeWriter`、`widget.CharacterRange`、`host.HoverDamageView`。
- **最小用法**：只读大文本用 `TextView`：实现有界的 `LogSource` 或 `BoundedLogSource`，只请求可见行，按需 `SetWrap(true)`/`SetCharacterSelectionEnabled(true)`；行/字节偏移的字符范围规则见 [LARGE_TEXT.md](LARGE_TEXT.md)。日志用 `LogView`（`Draw(f,id,cmd,b,src)`、`Wheel`、`Drag`、`Click`、`Key`）；差异用 `ComputeDiff(left,right)` 后 `DiffView.Reset(lines)`，原地修改 `Lines` 后必须重 `Reset`。完整示例见 [textviewer](../examples/textviewer/main_windows.go) 与 [gallery/text_windows.go](../examples/gallery/text_windows.go)。
- **状态归属**：`LogSource`/`BoundedLogSource` 持有有界行缓存与驱逐计数，`TextView`/`LogView`/`DiffView` 持有滚动、选区、搜索和命中状态；搜索/文件扫描由业务后台按代次更新，过期结果不得覆盖当前源或选区。大文本与导出使用分块写入，不拼整张大字符串复制到剪贴板。
- **常见错误**：每帧把全文件复制到 `[]string`；把 `LogView`/`DiffView` 的无选区状态当选中第一行；滚出缓存后仍持有旧选区索引；把同步全量搜索放 `Draw`；忽略 `TextView` 字符范围与行列 1-based 的差异。差异原地改 `Op` 后不 `Reset` 会导致跳转和缓存读到旧索引。
- **真实限制**：`TextView`/`LogView` 是虚拟化只读视图，不是完整代码编辑器/语法高亮；搜索批次有命中/字节/行预算，超长单行有额外重读成本；真实超大文件的内存/磁盘峰值与 Win7 目标机需另测；复制/选区只保证有界缓冲。详见 [LARGE_TEXT.md](LARGE_TEXT.md) 与 [RESOURCE_STRESS.md](RESOURCE_STRESS.md)。

## 9. 树、卡片、属性与导航容器

- **公开符号**：`widget.Tree`、`widget.TreeTable`、`widget.TreeTableNode`、`widget.CardGrid`、`widget.PropertyGrid`、`widget.KeyValueEditor`、`widget.SideNav`、`widget.SideNavItem`、`widget.NavRail`、`widget.Stepper`、`widget.StepState`、`widget.Toolbar`、`widget.TabBar`、`widget.Tabs`、`widget.Breadcrumb`、`widget.Drawer`、`widget.CommandPalette`、`widget.SectionHeader`。
- **最小用法**：树用前序 `[]TreeTableNode{Key,Depth,Expanded,HasChild}` 调 `TreeTable.Reset(nodes)`，`Toggle(key)` 翻转有子项节点后重建可见索引；`TreeTable.Draw(f,id,cmd,toggleCmd,b,cols,src)` 复用 `Table` 表头/列宽/选区，`Node(id)` 解析折叠箭头；卡片用 `CardGrid.Draw(f,id,cmd,r,total,drawCard)` 只画可见范围并 `Wheel`/`Drag`/`EnsureVisible`；导航用 `SideNav.Draw(...,feedback)` 并转发命令；长内容用 `ScrollView`/`PropertyGrid`；示例见 [examples/controls](../examples/controls/main_windows.go) 与 [examples/gallery](../examples/gallery)。
- **状态归属**：树展开状态、卡片/属性滚动、选中项和分组折叠状态归视图；`TreeTable`/`CardGrid` 只缓存几何和视图索引；`SideNav`/`Toolbar` 的隐藏项/更多菜单绑定到各自命令，不把窗口状态存进控件全局。
- **常见错误**：树节点深度跳级或 Key 重复；把 `Node(id)` 当成行主键；卡片对全部数据一次性创建子控件/命中；导航按钮没有非零唯一命令；`PropertyGrid` 在行数据变化后复用旧 `Key`；滚动区域手工减去 `ScrollView` 已经平移的偏移（应直接使用回调传入的 `content`/`viewport`）。
- **真实限制**：`TreeTable` 自身不含异步懒加载请求逻辑（`HasChild` 可配合业务加载），卡片/属性网格虚拟化仍由可见范围决定，不保证每帧零分配；`CommandPalette`/`Drawer` 必须绘制在视图最上层，不能通过 `OpenOverlay` 挂原生输入框。详见 [API 指南](API.md)、[examples/controls](../examples/controls/main_windows.go)。

## 10. 图表、进度与图标

- **公开符号**：`widget.BarChart`、`widget.BarItem`、`widget.GaugeRing`、`widget.Plot`、`widget.PlotPoint`、`widget.Spinner`、`widget.IndeterminateProgress`、`widget.Progress`、`widget.SkeletonRect`、`widget.SkeletonLines`、`widget.Badge`、`gfx.NewIconGrid`、`gfx.IconCache`、`gfx.Raster`。
- **最小用法**：`BarChart{Items: []BarItem{{Label:"甲",Value:30,Tone:widget.ToneAccent}}, Max:0}.Draw(f,r)`；`GaugeRing(f,r,fraction,center,sub,tone)`；动画只在本帧实际绘制时调用一次 `f.WakeAt(time.Now().Add(33*time.Millisecond))`，无后台 ticker；`Button(...,Primary|Loading)` 自带 loading 状态；图标按固定 `IconID` 通过 `IconCache.Draw` 回调绘制。示例见 [examples/monitor/draw_windows.go](../examples/monitor/draw_windows.go)、[examples/gallery](../examples/gallery) 与 [examples/hello](../examples/hello/main_windows.go)。
- **状态归属**：图表数据/最大值/颜色 tone 归视图；`Raster`/`IconCache` 属于窗口并在关闭/主题/DPI 变化时由宿主释放；图表不持有后台数据源，不自动采样。
- **常见错误**：在 `Draw` 里启动 goroutine/计时器驱动动画（应由 `WakeAt` 触发重绘）；把超上限数据截断不标明；每帧新建 `gfx.NewDIB`/`NewCompatible`/`Raster` 不关闭；图标缓存超过上限（缓存最多 128 张、边 ≤64 物理像素，超出直接绘制）。
- **真实限制**：图表是轻量即时绘制控件，不提供坐标轴交互、数据缩放、导出图片或海量点自动抽稀；`Plot` 缺失点用 `Break` 断开，不自动插值；真实每帧像素/句柄稳定性以 96–192 DPI、浅深主题与 30 轮门禁为准，实机显示器切换另测。详见 [REFERENCE](REFERENCE.md) 与 [examples/gallery](../examples/gallery)。

## 11. 图片、图形与离屏绘图

- **公开符号**：`gfx.NewImage(image.Image)`、`Frame.Image(r,img)`、`gfx.NewDIB`、`gfx.NewCompatible`、`gfx.Flush`、`Surface.Pixels`/`Close`、`gfx.Raster.FillAlpha`/`RoundedAlpha`/`Composite`/`WithMask`、`Frame.FillAlpha`、`Frame.WithClip`、`gfx.PNG`（示例用法见 `examples/hello`）。
- **最小用法**：标准库 `image/png`/`jpeg`/`gif` 解码后用 `gfx.NewImage` 转预乘 BGRA DIB，`defer img.Close()`，在 `Draw` 中 `f.Image(rect,img)`；离屏 DIB 在锁定 UI 线程创建，GDI 写入后 `gfx.Flush()` 再读 `Pixels()`，最后 `Close()`；`Frame.WithClip` 同时裁剪 GDI、Hit 与子窗口。
- **状态归属**：`gfx.Surface`/`Image`/`Raster` 由创建者持有并释放；窗口持有的资源在窗口销毁时释放；不要把 `Surface.Pixels()` 切片或 DC 句柄跨释放/跨窗口保存。`WithMask` 回调内临时覆盖率掩码不得保存。
- **常见错误**：不检查 `NewDIB`/`NewImage` 返回 nil；在绘制回调外读未 `Flush` 的像素；透明图片直接当不透明贴图；在高 DPI 下用物理像素尺寸当逻辑尺寸；在后台线程调用 GDI；窗口资源跨窗共享。`Raster` 暂存位图按预算复用，不要用超大临时位图绕过预算。
- **真实限制**：`NewCompatible` 没有 CPU 像素视图；`NewDIB` 单块上限 16,777,216 像素，超预算自动分条/分块；图片缩放与混合在 CPU/GDI 路径实现，不提供 GPU 加速或完整图像编辑能力。详见 [gfx 资源约定](UI_DESIGN_SPEC.md)、[examples/hello/main_windows.go](../examples/hello/main_windows.go) 与 [REPAINT.md](REPAINT.md)。

## 12. 后台任务、取消、代次与释放

- **公开符号**：`host.Window.Post`、`host.Window.Done`、`context.Context`、`widget.PageLoader`、`widget.CellExport`、`widget.BoundedLogSource`、`ui` 回调类型、`Window.HandleSessionEvent`/`SessionSuspended`、`host.RunChecks`、`uitest.StableHandleBaseline`。
- **最小用法**：在 `Activate`/命令启动 `context.WithCancel` 后台任务，快照当前源/版本号，完成后只在最新代次且窗口仍存活时通过 `w.Post` 更新状态；`Done` 关闭后停止/丢弃结果。长任务按块检查取消、分块读取；`PageLoader.Load`/`CellExport.Start` 只交付最新请求；关闭窗口取消任务并等待/释放自有资源。示例见 [textviewer](../examples/textviewer/main_windows.go)、[controls/p29_windows.go](../examples/controls/p29_windows.go) 与 [独立消费测试](../uitest/consumer_windows_test.go)。
- **状态归属**：任务代次、取消函数、临时路径与资源句柄归窗口/视图所有；后台只持有不可变或调用方保证线程安全的输入快照，不持有 `Frame`/HWND/可变视图；`Done` 后不再向窗口投递有效更新。
- **常见错误**：后台直接把结果写 `v.field` 或调用 `w.Invalidate`（必须 `Post`）；只用 `Post` 返回 `false` 判断队列满却不监听 `Done`；取消后仍提交旧代次覆盖新结果；在 UI 线程等待后台 `Post` 造成死锁；临时文件未在取消/失败时清理；关窗后仍保留 timer/goroutine/文件句柄。`RunChecks` 只接受隔离桌面，不能绕过它直接弹正常桌面窗口。
- **真实限制**：`Post` 队列每窗最多 64 项，满时返回 `false`；窗口关闭后未执行回调丢弃；没有全局调度器，线程池/重试策略由业务实现并在测试中覆盖取消、失败、过期和资源释放。句柄门禁预热后用只读 `GetGuiResources` 等测量 GDI/USER，要求同状态净增长 ≤0，不允许用强制 GC/裁剪工作集掩盖泄漏。参考 [API 指南的生命周期章节](API.md)、[RESOURCE_STRESS.md](RESOURCE_STRESS.md) 与 [VISUAL_TESTING.md](VISUAL_TESTING.md)。

## 13. 状态反馈、空态与反馈控件

- **公开符号**：`widget.StatusBar`、`widget.StatusItem`、`widget.Alert`、`widget.EmptyState`、`widget.Badge`、`widget.Feedback`、`widget.Pager`、`widget.Progress`、`widget.Spinner`。
- **最小用法**：每视图持有 `widget.Feedback`，在 `Draw` 末尾 `v.feedback.Draw(f)`；操作结果用 `Toast(w,text,danger)`，悬停提示用 `Tooltip`；底部状态用 `StatusBar(f,r,items)`；错误/空态用 `EmptyState` 或 `Alert`，不要用原生 `MessageBoxW`；分页用 `Pager.Handle` + `Draw`。模板 `templates/workbench` 展示状态栏、Toast、空详情和按钮抑制。
- **状态归属**：状态文字/错误/分页数据归视图；`Feedback` 每视图一份，`Pager.Loading` 由当前请求状态同步；`EmptyState`/`Alert` 的操作命令由视图在 `Activate` 处理。
- **常见错误**：在 `Draw` 中把 `Toast` 当持久通知（有有效期）；多条消息同帧叠加（宿主只显示最后一条，短消息优先）；`Pager.Loading` 不置位允许重复翻页；错误文本里写入密码、令牌、剪贴板内容或绝对敏感路径；状态栏/空态超出窄窗不裁剪导致叠字。
- **真实限制**：状态栏/空态是单行或固定高度布局，长文本需业务截断或放入 `Alert`/滚动区域；`Toast` 不做交互；`Progress` 只接受 0..1，进度未知用 `IndeterminateProgress`/`Spinner`。详见 [REFERENCE](REFERENCE.md) 与 [UI 规范](UI_DESIGN_SPEC.md)。
