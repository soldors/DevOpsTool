# WinUI 接入指南

从 [README 的可运行窗口](../README.md#接入其他项目) 开始。发布前按本地路径 replace 引用整个模块。消费项目只导入 `github.com/soldors/winui/gfx`、`host` 和 `widget`。完整类型和函数签名见 [公开声明](REFERENCE.md)。可在模块根目录用 `go doc -all ./host` 查看原始注释。

## 专题指南

- [通用布局系统与 Arranger](LAYOUT.md) 介绍 `Row`、`Column`、`Grid`、`Stack`、`SplitPane`、统一 `Padding`/`Gap`/`CellSpec` 约束、复用与 DPI 换算，以及 `examples/layout`。
- [表格筛选、布局与批量编辑](TABLE_WORKFLOW.md) 介绍 `ColumnFilterSet`、`TableView.ResetFiltered`、`TableLayout` 和 `ParseTableTSV`。批量编辑需要实现 `TableBatchSource`，由数据源原子检查版本和旧值。`TableBatchEditor.Capture` 与 `ApplyPaste` 或 `ApplyFill` 配对使用。每表单独持有 `TableHistory`，换源、关闭时清空。示例见 [controls](../examples/controls/p29_windows.go)。
- [兼容性](COMPATIBILITY.md) 与 [离线候选验证](RELEASE.md) 介绍冻结基线、公开声明差异、模板接入和双架构验证。
- [中文输入与只读无障碍](ACCESSIBILITY.md) 介绍 `Window.IMECandidateBounds` 的物理坐标、输入焦点与 UIA 只读语义：旧 `AccessibilityView` 根行为保持兼容，可选 `host.AccessibilityTreeView` 提供自绘控件 Fragment 子树与 `widget.Table.AccessibilityTreeNodes` 只读 Grid/GridItem 语义（原生 Edit 不重复代理、不暴露编辑值或业务正文），以及作用域快捷键冲突检测（`ShortcutTable`/`ShortcutConflictError`）、`Window.MoveFocus` 方向导航、`Window.EnableHighContrast`/`gfx.HighContrastTheme`/`widget.HighContrastFocusFrame` 高对比度与焦点框、`Window.HandleSessionEvent` 会话锁/RDP 冻结恢复。
- [局部重绘与文字测量](REPAINT.md) 介绍 `host.HoverDamageView`。仅当视图能覆盖新旧指针影响的全部像素时才返回局部矩形。无法确定时返回 `false` 请求整窗重绘。
- [有界日志与大文本](LARGE_TEXT.md) 介绍 `TextView`、`BoundedLogSource`、分批搜索和选区导出。按需调用 `SetCharacterSelectionEnabled(true)` 和 `SetWrap(true)`。字符范围 `CharacterRange` 的行号和 UTF-8 字节偏移从 0 开始，终点不含在内。`JumpToLine` 与 `CurrentMatchPosition` 的行列从 1 开始，列按 Unicode 码点计算。实现 `TextRangeWriter` 可在导出时保留原始换行符。
- [视觉回归](VISUAL_TESTING.md) 介绍测试包 `uitest` 的场景检查、对照样例和失败证据。测试只使用合成数据。
- [多窗口布局](WINDOW_STATE.md) 介绍按窗口键保存与恢复布局，以及显示器和工作区变化时的位置重检。

## 一次窗口的生命周期

1. 在主 goroutine 调用 `host.Run`。启动回调在固定线程执行，通过 `App.Open` 创建一个或多个窗口。Options 的宽高和最小尺寸使用 96 DPI 逻辑像素。最后一个窗口销毁后退出消息循环。启动回调返回错误会清理已打开的窗口。
2. 每个窗口分配一个实现 `host.View` 的实例。持久状态存于实例，`Draw` 只绘制和登记控件。只在当前帧使用 Frame、DC、Fonts、Raster 和 Icons。Bounds 是标题栏下方的物理客户区。用 `f.Px` 换算尺寸，避免二次缩放。
3. 用 `f.ID(localKey)` 生成非零控件标识。循环时以模型键配合 PushID / PopID 或 HashID 分组。同帧标识不能重复。CommandID 可以由多行共享。按下和松开匹配后宿主调用 Activate，处理完成会触发重绘。
4. 从后台线程只调用 Window.Post 和 Done。Post 返回 false 表示队列满或已关闭。生产者应合并更新或限速，Done 关闭后停止。过期投递需要核对请求代次。窗口关闭时未执行的回调会丢弃。不可在 UI 线程等待依赖 Post 的后台任务。
5. 切换主题用 SetTheme。OpenModal 只禁用所属窗口，沿用同一消息循环。通过 App.Open 或 Window.OpenModal 创建的窗口由 Close 异步请求关闭。关闭按钮、Esc、所有者先关闭均须允许用户放弃草稿。参考 [备注编辑器](../examples/controls/note_windows.go)。

## 键盘、窗口与光标

- `KeyView.Key(w, KeyEvent)` 处理未消费的按键。浮层、输入法组合和已聚焦的原生编辑框优先。Tab 移动焦点，Enter 和空格优先激活当前控件，Esc 先取消按压，再交给视图，未消费时尝试关闭模态窗。Ctrl+C 优先交给 CopyView。可读取 `Key`、`Ctrl`、`Shift`、`Alt`、`Repeat`。Alt+字母支持系统键消息，Alt+F4、Alt+空格保留给系统。
- `Edit.Navigate` 默认为 false。单行搜索框设为 true 后，非组合期的无修饰 ↑↓ 可由 KeyView 接收。命令面板已启用。普通编辑框保留原生方向键及复制粘贴操作。
- `CloseView.CanClose(w)` 拦截用户主动关闭（标题栏关闭按钮、Alt+F4、WM_CLOSE），返回 false 保持窗口；`Window.Close()` 是程序化关闭并绕过拦截。文件选窗或已打开模态子窗时 WM_CLOSE 不直接关闭主窗。
- `Frame.Cursor(r, Cursor)` 按绘制顺序登记客户区光标区，后登记覆盖先登记；拖拽捕获期间保持按下时的光标。`Cursor` 提供 Arrow/Hand/IBeam/SizeWE/SizeNS，非客户区缩放边框仍由系统处理。
- `Options.TopMost`、`Window.SetTopMost(top)` / `TopMost()` 切换置顶带；`Options.IconICO` 与 `Window.SetIconICO(data)` 从 .ico 字节加载并设置大/小图标，旧句柄由宿主释放，无效数据返回错误且不改状态。
- `Placement` 使用物理屏幕坐标与窗口外框尺寸（`Maximized` 保留还原矩形）。`Options.Placement` 打开时会钳制到最近连接监视器的工作区，`Maximized` 以 `SW_SHOWMAXIMIZED` 展示；`Window.Placement()` 通过 `GetWindowPlacement` 返回还原矩形。
- `WindowState` 由应用按稳定窗口键保存。在 UI 线程调用 `w.CaptureWindowState(key)`，成功后保存返回值。下次打开前调用 `state.RestorePlacement(minWidthPx, minHeightPx)`，仅在成功时设置 `Options.Placement`。显示器变化时可调用 `w.RecheckPlacement`。详见[窗口状态与恢复](WINDOW_STATE.md)。
- 实现 `DropView.Drop(w, paths, point)` 的窗口打开时自动 `DragAcceptFiles`；Explorer 投下的 Unicode 路径（支持超长）与客户区物理像素落点在 `WM_DROPFILES` 中交付，`DragFinish` 必定执行，文件选窗/模态期间不回调。
- `Frame.WithClip` 对图片与背景材质文字保留原布局，只绘制视口内的像素。绘制段落使用 `Frame.TextWrapped(r, role, ink, text)`，与 `Font.WrappedHeight` 共用断行方式和中日韩字体回退。材质生效时单行与折行文字都保留背景 Alpha。直接向 DIB 合成时，可用 `gfx.Raster.TextAlphaClipped` 或 `gfx.Raster.TextWrappedAlphaClipped` 分别传入布局矩形和裁剪矩形。
- `Window.NewTray(TrayOptions{Tooltip, IconICO, OnEvent})` 为托盘图标持有独立资源。创建失败会返回错误，只有成功后才应隐藏主窗。单击在松开时触发一次，双击后的最后一次松开不再派发单击。Explorer 重启时自动重新注册，若所有图标都恢复失败则显示隐藏的窗口，未附着时更新和通知返回错误。窗口关闭时自动释放托盘资源。隔离桌面测试使用内存模拟。
- `Window.Hide()` 和 `Show()` 保留最大化状态。最小化时 Show 恢复窗口。

## 布局和输入

| 需求 | 调用与约束 |
| --- | --- |
| 混合固定和弹性尺寸 | Layout 传物理边界、逻辑间距、Track.Min 与 Grow。使用返回的矩形，重用切片前确认旧帧不再持有它。 |
| 通用组合布局 | 调用方持有零值 `widget.Arranger`，按 DIP 写 `Padding`/`Gap`/`CellSpec{Min,Max,Grow}`，调用 `Row`、`Column`、`Grid`、`Stack`、`SplitPane` 得到物理矩形；复用 `dst[:0]` 与同一 Arranger，详见 [LAYOUT.md](LAYOUT.md)。 |
| 拖动 | 实现 DragView，仅在匹配分隔条、列分隔线或滚动条命令时返回 true。start 表示重新抓取，捕获丢失后可能没有结束回调。Split、Table、ScrollBar 各自保持独立状态。 |
| 列表与树 | ListRange 返回半开区间，仅含完整行。Table 按视口请求 RowKey 和 CellText，列宽和排序由调用方管理。Tree.Reset 需要根深度为零的前序数组，子层最多加一。Toggle 仅改变有子项的节点。 |
| 滚轮 | WheelView 收到物理客户区坐标与有符号增量。每 120 单位一格，应累计不足一格的余量。打开菜单时由浮层接收导航。 |
| 滚动容器 | 每个滚动区域持有一个 `widget.ScrollView`；`Draw(f,id,barCmd,r,contentHeight,body)` 在右侧预留 `f.Px(12)` 滚动条并把平移后的 content 与 viewport 传入 body。`Wheel` 每 120 单位一步且保留余量，`Drag` 代理内部 ScrollBar，`EnsureVisible` 让 `content.Top` 相对坐标的项完整可见，内容变短/窗口变高自动钳回。滚动内的 TextField 用 `widget.TextFieldIn(...,viewport)`；`Frame.WithClip` 同时裁剪 GDI、Hit 与原生 Edit，完全滚出的 Edit 自动隐藏而不被销毁。 |
| 表单 | Button、Select、Radio、CheckBox 和 Switch 返回 State，使用 Activate 改变业务状态。Progress 接受 0 到 1 的比例。TextField 每帧传同一个 Edit 指针，检查返回错误。组合输入完成后读取 Value。 |
| 自定义子窗 | NativeChild.Create 返回初始隐藏、父子关系正确的 HWND。Layout 在布局变化时接收 DPI 和 Theme。Frame.MountChild 逐帧登记并指定裁剪视口。实例按所属窗口持有，卸载后不再使用原 HWND。 |
| 多标签 | 短列表用 Tabs。可关闭页面用 TabBar，分别分配选择、关闭、前翻和后翻命令，调用 Handle。页面数据与页面生命周期由业务维护，有未保存数据时可先拦截关闭命令。 |
| 溢出和右键 | 用 Toolbar.Draw 登记普通命令。在“更多”的 Activate 调用 OpenMore。右键采用 ContextView，传给 OpenContextMenu 的点已换算到客户区。菜单命令非零且各不相同。 |
| 消息 | 每个视图持有 Feedback，先用 Tooltip 标记区域，最后一次调用 Draw。Toast 接受错误标志。遮挡原生子窗时保留编辑焦点。自定义交互浮层使用 OpenOverlay，按需实现 OverlayFocus 和 OverlayNavigator。 |
| 文件选择 | 在 UI 线程调用 ChooseFile、ChooseFiles 或 ChooseFolder，分别选择单个文件、多个文件或一个目录。调用方负责 I/O。 |
| 剪贴板 | CopyText 或 ReadText 先返回提交错误。提交成功后，在窗口存活时通过回调交付结果。每窗最多一个请求，打开争用逐步退避，写入步骤不重试。超时后实际传输可能仍在结束，避免盲目重发。标准 GUI 测试拒绝使用共享剪贴板或交互文件选窗。 |

### 输入框与回车

`Frame.FocusedEditID()` 返回本窗口中当前持有原生焦点的 `Edit` 标识，其他情况返回 0。虚拟列表在刷新上一帧的命中表前，用此标识定位活动行。即使焦点消息之后立即滚动，也能保留正在组合的文字。滚出视口的活动输入框不参与点击、Tab 顺序或快照合成。

单行输入框的中文及混排占位提示复用当前窗口的正文字体与中文回退字体。设置 `host.Edit{Submit: applySettings}` 后，按回车先同步 `Value`，再以输入框的 WidgetID 和指定命令调用 `View.Activate`。默认值 0 不提交。输入法组合时回车由 IME 处理。所属窗口有模态子窗、文件选窗或浮层时暂停提交。应用逻辑负责校验和决定是否关闭弹窗。

单行编辑默认按 Esc 清空内容，在模态窗口中默认关闭弹窗。可通过 `Cancel` 指定 Esc 命令。输入法组合过程中第一次 Esc 仅取消组合。只读框和多行框在普通窗口按 Esc 不清空。模式切换会重建原生控件，保留已提交的文本，选区和撤销历史会重置。

- `Monospace` 使用本窗的等宽字体，切换 DPI 时自动更新。多行占位提示支持换行和中文回退。输入法组合期间按 Esc 会恢复上次确认的内容。
- `Multiline` 启用自动折行、垂直滚动和回车换行。内容以 CRLF 保存，不能同时配置 `Password` 或非零 `Submit`。
- `ReadOnly` 禁止用户改写，仍可选中文本。`Password` 只遮罩显示，`Value` 仍是明文，避免写入日志或持久化。
- `widget.ValidateForm(fields)` 依次更新每项 `Field.Err`，下一帧聚焦首个无效输入框。可选空项跳过自定义校验。十进制范围校验用 `NumberRange(min,max)`。
- 整数步进用 `NumberEdit{Min:1, Max:10, Step:1}`。传递独立的减少和增加命令给 `Draw`，在 `Activate` 中调用 `Adjust(false)` 或 `Adjust(true)`。将 `&n.Edit` 和 `n.Validate` 注册到表单，输入中间态允许不完整文本，提交时统一校验。
- `ComboBox.Draw` 将回车和下拉按钮绑定到同一命令。收到命令调用 `Open(w,items)` 按输入内容做不区分大小写的子串筛选，选中后用 `Choose(items,cmd)` 回填。保持组件实例稳定，保证命令号互不冲突。

### 表格与交互

`RowSelection` 仍按稳定行键保存选区。Shift 选择百万行时，时间和存储量随选中行数增长。大幅缩小范围或逐步取消选择时，框架会重建小映射。`TableView` 的过滤索引和 `TreeTable` 的可见行索引在结果大幅缩小时也会释放原数组。

表格行键和列键均应稳定、唯一、非零。列定义建议使用具名字段。默认沿用单选 `Selected`，需要多选时在初始化阶段设置 `table.Selection = &widget.RowSelection{}`。

~~~go
// 在 Activate 的表格分支处理行点击。先单独处理表头和分隔线。
a := w.Activation()
if table.SelectRow(id, src, total, a.Ctrl, a.Shift) && a.Double {
    row, column := table.CellAt(a.Point)
    // 按 row 和 column 记录编辑目标，下一帧在 CellRect 返回的可见区域挂载 TextField。
    beginEdit(row, column)
}
~~~

行模式继续沿用上面的 `Activate` 双击路径。单元格模式可把 `Table.Editor` 指向调用方持有的 `CellEditor`（单原生 EDIT、稳定行列键、独立草稿 token），并实现 `host.DragPressView` 让双击命中可编辑正文时第二次按下不认领拖动：宿主随后只在同目标抬起时调用一次 `Activate(Double=true)`。旧 `host.DragView` 不变。

普通点击替换选区，Ctrl 切换单行，Shift 按当前顺序选范围，Ctrl+Shift 追加范围。选择状态按主键保存。更换数据源时可主动调用 `Selection.Clear()`。窗口仅在派发命令期间提供本次 `Activation`，其中 `Point` 为客户区物理坐标。键盘激活时 `Pointer` 为假。

- 实现 `host.CopyView.Copy(w,id,cmd)` 接收自绘控件的 Ctrl+C。先核对焦点命令，再把 `table.TSV(src,total,cols,true)` 传给 `w.CopyText`。结果仅包括当前传入数据源中的已选行和可见列，按数据源顺序排列，最后一个参数控制是否带表头。原生输入框自行处理复制。
- 列设置使用 `Column.Hidden`、`MoveColumn`、`SaveColumns` 和 `RestoreColumns`，快照存储位置由调用方决定。表头分隔线拖动用 `Resize`。在布局调整模式用 `Reorder` 接管表头拖动，拖动期间不派发排序点击。
- 启用 `Horizontal` 后，`Frozen` 指定左侧冻结的可见列数。用逻辑像素设置 `ScrollX`，每帧按 `MaxScrollX` 限位。窄窗口会为滚动列留出空间。`PaintCell` 返回 true 时跳过默认文本绘制，绘制必须限制在传入的 `TableCell.Rect` 内。
- 可选矩形单元格选区：调用方持有零值 `widget.CellSelection`，把地址赋给 `table.CellSelection` 启用（`nil` 保持原行选择、`Selected`、单击、Ctrl/Shift 多选、排序、编辑和 `Table.TSV` 语义，也不改 `TableRows` 接口）。选区独立存储锚点与活动端点的非零稳定行列键和行号提示，常数空间，不复用 `RowSelection.keys`、无行键表，只存在一个连续矩形。查询用 `Active()`、`Anchor()`、`Endpoint()`、`Size(cols)`（列数为 `cols` 中非隐藏列范围内的列数），清空用 `Clear()`。
- 视图顺序与矩形范围：行范围是当前源视图顺序中两端点行号之间（含两端）的行，列范围是当前 `cols` 中非隐藏列顺序里两端点列键之间的列，因此隐藏列跳过、`MoveColumn`/`RestoreColumns` 后按新顺序取列。单元格高亮绘制该矩形落在当前视口内的可见部分；导出包含两端点间的全部行与当前非隐藏列（包括因横向滚动暂时在视口外的非隐藏列，隐藏列仍跳过），行序与可见列顺序均与当前视图一致。
- `Frame.ClipBounds()` 返回当前绘制区域与各层 `WithClip` 视口的交集。单元格点选与拖动使用这份物理坐标范围。单列 CSV 的空值输出为 `""`，防止读取器跳过整条记录。
- 点选、Shift 延伸与拖动：实现 `host.DragView` 时先处理滚动条自身命令、`table.Resize`（以及需要时的 `table.Reorder`），再把剩余表格拖动转发给 `table.DragCells(src, total, pt, start)`。`DragCells` 只认领落在已绘制数据单元格上的按下，表头（排序、`Reorder`）、表头分隔线调宽（`Resize`）和滚动条均返回 false 不被抢占。由于宿主协议在 `Drag` 的 `start=true` 返回 true 后把后续移动和抬起交给 `Drag` 而不再派发 `Activate`，`DragCells` 在按下瞬间完成单击选中（或按住 Shift 时按 `win32.Shift()` 延伸锚点），后续拖动向四个方向延伸；越出正文四边时 `Draw` 用 `Frame.WakeAt` 在 UI 线程按时间继续滚动（`Offset` 每次一行的增量、横向 `ScrollX` 每次 48 逻辑像素的增量，受 `MaxScrollX` 与冻结列约束），即使指针停止移动也会推进端点；回到视口、抬键、捕获丢失、失焦、外部换页（`Offset`/`ScrollX` 被外部改动）、浮层/模态或关窗都会停止。每帧绘制前的自动滚动判断只读取上一帧视口、当前指针和 O(1) 端点提示，不扫描百万行、不调用 `CellText`。需要显式修饰键参数的程序化点选/Shift+单击调用 `table.SelectCellAt(src, total, pt, shift)`（当次调用立即生效）。需要双击正文编辑时实现可选 `host.DragPressView.DragPress`，通过 `w.PressInfo()` 读取本次按下的 `Widget/Command/Point/Pointer/Double/Ctrl/Shift`，把拖动转发给 `table.DragCellsWithPress(src, total, pt, start, press)`；对可编辑单元格的系统双击，它在 start 返回 false，宿主沿用原协议在抬起时派发一次 `Activate(Double=true)`。`w.DragOwner()` 在拖动认领期间返回当前归属（捕获丢失/失焦/取消即清除），供视图在 `Draw` 中停止自己的拖动状态。`CellSelection == nil` 时旧行模式行为不变。
- 键盘导航与 Ctrl+A：`table.Key(src, total, cols, ev)` 处理单元格模式的 ↑↓←→、Shift 扩展、Home/End（到当前行首尾可见列）、Ctrl+Home/End（整表首尾非隐藏列）、PageUp/PageDown（每次一视口）、Ctrl+A（以当前过滤结果首尾行键和首尾非隐藏列键直接建立选区，只读 2 个 `RowKey`、不调用 `CellText`、不建行键 map；空表或全隐藏列清空）。左右移动按 `cols` 非隐藏顺序跳过隐藏列并遵循重排；水平滚动按列宽增量定位并保留冻结列；F2 通过 `BeginEditSelection`/`BeginEdit` 进入编辑，重复/未启用时不消费行模式。`SelectAllCells` 与 `RevalidateCells` 也可直接调用；排序/过滤/翻页/列显隐/重排或换源后调用 `RevalidateCells`，选区与活动编辑器按稳定键定位，失效的行/列会清理（编辑器取消且不写入）。
- 单元格编辑：`CellEditor{Edit host.Edit, Editable, Apply, Submit, Cancel, Tab}` 由调用方持有并赋给 `table.Editor`；`Editable` 缺省全部正文格可编辑，`Apply(target CellTarget, text string) error` 负责业务校验与提交（返回错误保留草稿、错误文本和原生焦点）。`BeginEdit(src,total,cols,row,col)` / `BeginEditSelection` 以稳定行列键和递增 `EditToken()` 建立独立草稿，`Table.Draw` 用 `CellRect` 和表格视口挂载唯一 `host.Edit`（离屏时保留/停放焦点但不重挂或丢失草稿）。`SubmitEdit(src,total,cols)` 是 Enter 尝试提交（重复调用幂等，不再 Apply）；`CancelEdit()` 是 Esc 取消；`TabEdit(w,src,total,cols,back)` 提交成功后按当前可见非隐藏列/源顺序移到下一个或上一个 `Editable` 格，跳过不可编辑格与隐藏列，到头不环绕（关闭编辑器）。校验失败或 `ErrCellEditTarget`（行/可见列失效）不会调用 Apply；失焦只取消草稿，绝不自动写入。`Editing()`、`EditTarget()`、`EditError()` 可查询当前状态。原生 EDIT 继续优先获得 Ctrl+A/C、方向键与中文 IME；IME 组合中的 Enter/Tab 仍由 IME 处理，第一次 Esc 取消组合而不取消草稿。`host.Edit.Tab` 是显式命令路由（Shift 通过 `Activation.Shift` 传递），零值保持原控件 Tab 顺序。
- 数据或列变化后的显式重校验：在排序、筛选、分组、翻页、替换数据源或列显隐/重排之后、下一次 `Draw` 之前调用 `sel.Revalidate(src, total, cols)`（或在 `TableView`/业务视图更新后统一调用）。端点行号提示先按 `RowKey` O(1) 校验，失配才按稳定键做一次线性查找；若任一端点行键不存在，或端点列已隐藏/移除，或源为空，则安全 `Clear()` 并返回 false。`Draw` 本身绝不扫描全量数据（每帧至多 2 次提示索引 `RowKey` 校验，高亮不额外调用 `CellText`），未重校验且提示失效时暂不画旧位置高亮；`Write` 内部也会先调用 `Revalidate`，因此调用方漏调时也不会复制错误记录，而是清空或按新位置导出。仅滚动画布不需要调用。
- 流式导出：`sel.Write(w, src, total, cols, format, header)` 直接写入 `io.Writer`（内部 4 KiB `bufio.Writer` 缓冲，不拼整张大字符串），支持 `ExportTSV`（`ExportFormat` 零值）与 `ExportCSV`，`header` 控制是否写列标签，`CRLF` 分隔记录。TSV 对含制表符/CR/LF/双引号的单元格加双引号并把 `"` 写成 `""`（与 `Table.TSV` 同规则），CSV 对含逗号/CR/LF/双引号的单元格做同样引号转义；引号内原始文本（中文、空值、内嵌 CR/LF）原样保留。无选区（或 `s` 为 nil）、源为空时写 0 字节并返回 nil（即使 `header=true` 也不单独写表头）；无效 `format` 或 nil `w` 在有选区时返回错误；writer 写入或最终 `Flush` 失败立即返回错误。`Write` 现在委托给同一个 `Export(ctx, w, src, total, cols, format, header, progress)` 实现；`Export` 逐行检查 context 取消，`ExportProgress{Rows,Total,Bytes}` 只报告已处理的数据行与已刷新字节，进度约 20Hz 限频且成功 Flush 后必报最终值。`Write` 从不操作剪贴板；直接复制到剪贴板时先写入有界缓冲（`examples/controls` 保留 4096 格并新增 4 MiB UTF-8 总限额，包含表头和转义；在写入过程中超限即拒绝，不先拼完整巨串，并提示改用流式文件导出），再用 `w.CopyText` 异步提交并回报失败。
- 后台导出与原子文件：`CellExport`（零值可用，作为视图字段）通过 `Start(w, sel, src, total, cols, CellExportOptions{Path 或 Writer, Format, Header, Progress, Done})` 在 UI 线程快照选区端点与所选可见列键/标签后启动后台流式写入，旧入口 `Write` 与 `Export` 共用编码实现。`src` 必须是在导出期间不可变或由调用方保证并发安全的 `TableRows`（例如示例的不可变过滤/排序/稀疏修改快照）；工作线程不访问 HWND、Frame、可变视图或列切片。`Progress` 与 `Done` 通过 `Window.Post` 回到 UI 线程，`Done` 只在窗口仍存活且代次匹配时交付；`CellExport.Cancel()`、关窗和新的 `Start`（过时代次）不会误报成功。`Path` 模式在目标目录创建 `.winui-cell-export-*` 临时文件，写完后 Flush/Close 并原子重命名；取消、关窗、写入或重命名失败都会删除临时文件且不破坏原目标。`Writer` 模式直接写调用方提供的并发独占 `io.Writer`，不能回滚已写字节。无选区返回 `ErrNoCellSelection`；关窗导致的中止为 `ErrCellExportClosed`/`context.Canceled` 并带 `CellExportResult.Canceled`。

~~~go
var cells widget.CellSelection // 调用方持有；零值即无选区
table.CellSelection = &cells   // 在初始化或切换模式时设置；设回 nil 即恢复行模式

// DragView.Drag 中：c 为表格命令，且已先处理滚动条分支。
if table.Resize(cols, id, pt.X, start) {
    return true
}
return table.DragCells(src, total, pt, start)

// 数据排序/筛选/翻页或列显隐/重排后、下一帧 Draw 前：
cells.Revalidate(src, total, cols)

// 导出到小选区有界缓冲，再走现有异步复制（失败回报由回调负责）：
var buf strings.Builder
if err := cells.Write(&buf, src, total, cols, widget.ExportCSV, true); err != nil {
    report(err) // 写入失败处理
} else if err := w.CopyText(buf.String(), report); err != nil {
    report(err) // 未启动异步任务时也要回报
}
~~~

最小单元格编辑与自动滚动接入：

~~~go
var cells widget.CellSelection
var edit widget.CellEditor
var exportJob widget.CellExport

table.CellSelection = &cells
edit.Edit.Submit, edit.Edit.Cancel, edit.Edit.Tab = submitCmd, cancelCmd, tabCmd
edit.Editable = func(row, col uint64) bool { return col != 1 }
edit.Apply = func(target widget.CellTarget, text string) error {
    if err := validate(target, text); err != nil { return err } // 失败保留草稿/焦点
    store(target, text)
    return nil
}
table.Editor = &edit

// Activate 中：
switch cmd {
case submitCmd:
    table.SubmitEdit(src, total, cols)
case cancelCmd:
    table.CancelEdit()
case tabCmd:
    table.TabEdit(w, src, total, cols, w.Activation().Shift)
}

// View.Key（K 为 host.KeyView）：单元格模式直接转交表格。
func (v *view) Key(_ *host.Window, ev host.KeyEvent) bool {
    return v.cellMode && v.table.Key(v.src, v.total, v.cols, ev)
}

// DragView 的升级版 host.DragPressView：
func (v *view) DragPress(w *host.Window, id host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool {
    if v.table.Resize(v.cols, id, pt.X, start) { return true }
    return v.table.DragCellsWithPress(v.src, v.total, pt, start, w.PressInfo())
}

// 排序/过滤/换源/列变化后：同时重校验选区与编辑目标。
table.RevalidateCells(src, total, cols)

// 后台大选区导出（srcSnap 必须是不可变或并发安全的 TableRows 快照）：
_ = exportJob.Start(w, &cells, srcSnap, totalSnap, colsSnap, widget.CellExportOptions{
    Format: widget.ExportCSV, Header: true, Path: target,
    Progress: func(p widget.ExportProgress) { /* UI 线程：p.Rows/p.Total/p.Bytes */ },
    Done: func(r widget.CellExportResult) { /* UI 线程：r.Err/r.Canceled/r.Path */ },
})
~~~
- `TableView.Reset(src,total,keep,compare)` 在源或条件改变时建立索引，两个回调均接受原始行号。先筛选后稳定排序，可按多列比较。用 `Page(offset,limit)` 切页，传 `v.Len()` 和 `&v` 给表格。`Count()` 返回分页前的筛选条数。不要每帧重建索引。
- 远端分页由视图持有一个 `PageLoader`。在 UI 线程调用 `Load(w,offset,limit,fetch,apply)`，后台的 fetch 接受 context、偏移和页大小，返回从零索引的独立 TableRows、页内行数和错误。fetch 应响应取消，不能直接操作窗口。只有最新结果在 UI 线程触发 apply。在 UI 线程读取 `Loading()`。从请求被接受到结果交付前（含等待 UI 回调期间）返回 true，进入 apply 前、调用 Cancel 或窗口关闭后返回 false。再次加载会作废旧请求。网络访问、缓存策略和错误展示由业务层处理。

### 挂接已有 Win32 主窗

在拥有有效且已启用 HWND 的 UI 线程调用 `host.OpenOwnedModal(ownerHWND, options, view, onClose)`。调用立即返回，宿主继续在原线程分发所有窗口消息，后台任务仍可调用 `Window.Post`。请勿为此再启动 `host.Run`。无效、已禁用或跨线程的所有者会返回错误，打开失败时由调用方处理状态。

弹窗按所有者 DPI 和所在显示器工作区定位，仅禁用该所有者。Esc、标题栏关闭按钮和 `Window.Close` 都可关闭弹窗。外部挂接窗口在 UI 线程同步处理 Close，系统文件选择器打开时延迟到选择器返回。销毁时重新启用所有者，前台允许时恢复之前的焦点，清除路由与绘图资源后在 UI 线程回调 `onClose` 一次。调用方可在回调中释放视图状态。

自绘视图可实现 `host.KeyDownView` 的 `KeyDown(*host.Window, uint32) bool` 预处理普通按键。浮层与组合输入优先，返回 true 会拦截后续默认行为并重绘。旧版实现 KeyDown 的视图仍可直接使用。若旧代码显式声明了 `host.KeyView` 类型并依赖 KeyDown，请将类型名改为 `host.KeyDownView`。需要修饰键时实现 `host.KeyView.Key`。

### 状态、分页与调节

- `widget.Tone` 提供 `ToneNeutral`/`ToneAccent`/`ToneSuccess`/`ToneWarning`/`ToneDanger`。`Badge(f,r,label,tone,dot)` 画圆角胶囊徽章（可带左侧语义圆点），返回实际占用物理宽度以便同一行流式排布；它同时裁剪到 r 的宽度。
- `Alert(f,id,closeCmd,r,title,body,tone)` 是内联告警横幅：左侧语义色竖条、柔和语义底色、标题与自动折行正文；`closeCmd != 0` 时右上角登记可点击关闭按钮（`id` + `closeCmd`）。`EmptyState(f,id,actionCmd,r,title,detail,actionLabel)` 居中显示空态/错误重试占位，仅当 `actionCmd != 0 && actionLabel != ""` 才画动作按钮。`StatusBar(f,r,items)` 是底部高密度状态栏：顶部 1px 分隔线、`Theme.Bar` 底色、左右对齐分区；`StatusItem{Text, Label, Tone, Dot, Right, Align, Width}` 的 `Text` 为 `Label` 的别名，`Dot` 画语义圆点，`Right` 或 `Align == gfx.AlignRight` 归右侧，`Width > 0` 覆盖自然宽度。文案超宽由原生省略号裁切，窄窗按自然宽度比例收缩不溢出。
- `Pager{Page, PageSize, Total, Loading}` 的 `Page` 从 1 开始，`PageSize <= 0` 视为 20。`TotalPages()` 空数据至少返回 1；`Offset()` 返回 `(Page-1)*PageSize`（先按页数钳制）；`Clamp()` 规范化 Page/PageSize/Total；`Handle(cmd,prevCmd,nextCmd)` 在启用且未 Loading 时翻页并返回 Page 是否变化。`Draw(f,id,prevCmd,nextCmd,r)` 左侧显示“共 N 条 · 第 X / Y 页”（Loading 时附“加载中…”），右侧为上一页/下一页按钮：首页禁上一页、末页禁下一页、Loading 禁用两者；窄窗缩按钮并在剩余矩形用省略号截断文案，不叠字。
- `Slider{Min, Max, Step, Value, Disabled}` 是连续单值控件。`Draw(f,id,cmd,r)` 画圆角轨道、已选进度填充和抗锯齿圆钮，非禁用时登记 Hit 与手型光标并返回 `host.State`（悬停/焦点高亮）；`Drag(x,start)` 把客户区 x 映射到轨道 `[Min,Max]`、按 `Step` 吸附并钳制，值变化返回 true；`StepBy(delta)` 按步长增减（`Step <= 0` 时用 1）。可在 `Activate`/`KeyView` 中把左右键映射到 `StepBy(-1/+1)`。
- `Section{Command, Title, Summary, Expanded}` 与 `SectionHeader(f,id,s,r)` 提供可点击折叠分组头：按 `Expanded` 切换 chevron 方向，可选右侧 `Summary` 摘要。`SectionHeader` 只绘制并返回 `host.State`；点击后在 `Activate` 收到 `Command` 时由调用方翻转 `s.Expanded`，搭配 `ScrollView`/`Layout` 显示或隐藏分组内容。
- `PageLoader.Loading()` 报告最新请求是否仍在等待 fetch 或 UI 投递（窗口关闭后为 false，不依赖取消 goroutine 修改状态）。`Pager.Loading` 可据它设置；Loading 期间 `Handle` 不翻页且 `Draw` 禁用翻页按钮。

### 复合输入控件

- `SearchBox{Edit, Delay}` 是带防抖的搜索框。`Draw(f,id,clearCmd,r,viewport) (changed bool, err error)` 用 `f.Edit` 挂载输入框（同一 `id`）并在左侧画放大镜；有值且 `clearCmd != 0` 时右侧画 × 并登记 `host.HashID(id,2)`/`clearCmd`。文本变化会重置防抖起点并调用 `f.WakeAt(now+Delay)`（`Delay <= 0` 默认 250ms，零后台 goroutine）；只有到期后文本与 `committed` 不同才更新 `committed` 并返回 `changed=true`。调用方把 `Edit.Submit` 设为提交命令并在 Activate 中调用 `Flush() (string, bool)` 可跳过防抖；`Clear() bool` 清空 `Edit.Value`、已提交值与防抖状态并请求焦点。
- `PathField{Edit, ButtonLabel, Folder, Dialog}`：`Draw(f,id,browseCmd,r,viewport) error` 在左侧用 `TextFieldIn`（`host.HashID(id,1)`）挂载输入框，右侧放等高次按钮（`id`，默认文字「浏览…」）。`Browse(w) (string,bool,error)` 按 `Folder` 调用 `ChooseFolder` 或 `ChooseFile`，成功才回填 `Edit.Value`；`w == nil` 返回错误且不改值。`AcceptDrop(paths)` 供 `DropView` 把首个路径填入（会 trim 校验）。
- `TagChip{Label, Text, Command}` 描述单项胶囊（`Text` 为 `Label` 别名）。`MultiSelect{Items []MenuItem, Placeholder, Disabled}` 的 `Draw(f,id,cmd,r) host.State` 画选中芯片，芯片命中 `host.HashID(id,Command)` 并使用该 `Command` 作切换命令；放不下时右侧折叠显示 `+N`，空选择显示 `Placeholder`。`Open(w) bool` 用 `OpenMenu` 传入带 `Checked` 的当前列表（必须先在 Draw 后，anchor 已记录）；`Toggle(cmd) bool` 切换可用项并返回是否变化；`Selected() []host.CommandID` 返回已勾选命令。
- `TagInput{Tags []string, Edit host.Edit, MaxTags int}`：`Draw(f,id,submitCmd,r,viewport) error` 画芯片行，输入框跟随最后一个标签或溢出计数。没有标签时从左侧开始输入。内联 `host.Edit`（`Edit.Submit = submitCmd`，widget id 为 `host.HashID(id,1)`，芯片命中为 `tagCommand(id, 标签)`）。在 Activate 收到 submitCmd 时调用 `Commit()`：用 `Add(text) bool` 做 `TrimSpace`、拒绝空串/重复/超过 `MaxTags`，成功才清空 `Edit.Value`；`Remove(cmd) bool` 用芯片命令删除对应标签。
- `DateRange{Start, End time.Time}` 是本地日期零点闭区间并保证 `!End.Before(Start)`。`OpenDateRangePicker(owner, initial, choose) (*host.Window, error)` 打开模态：顶部四个预设「今天」「近 7 天」「近 30 天」「本月」（本月为 1 日至今天），月导航，两次点击日期确定起止（第二次早于第一次自动交换），区间内 `Theme.AccentSoft`、首尾 `Theme.Primary` 高亮；仅「应用」调用 `choose`. `DateRangeField(f,id,cmd,r,v,placeholder,disabled) host.State` 画表单触发框，空范围显示 `placeholder`，禁用无 hit。
- `KeyValueRow{ID, Enabled, Key, Value}` 的 `ID` 是稳定主键（不能用行号）。`KeyValueEditor{Rows}` 的 `Draw(f,id,addCmd,toggleCmd,deleteCmd,r,viewport) error` 只为视口内的行绘制 CheckBox + `Key`/`Value` `TextFieldIn` + 右侧「删除」按钮，底部「+ 添加行」；`f.PushID(row.ID)/f.PopID()` 隔离行内控件，Draw 建立 `Row(id) uint64` 的命中到行主键映射。`Toggle(rowID)`、`Remove(rowID)`/`Delete(rowID)` 操作状态，`Add() uint64` 生成不复用的新 ID，`Height(f)` 供 `ScrollView` 内容高度。将回调中的 content 与 viewport 原样传入，无需再次扣除滚动量。上下各最多预挂载一行，另保留实际有焦点的行。为了检查重复键，仍会遍历全部行 ID。
- `Link(f,id,cmd,r,label,disabled) host.State` 用主题强调色文字；悬停或聚焦显示 1px 下划线并登记手型光标，禁用态零 State 不登记命中。`ButtonGroup(f,group,r,items []Tab,active host.CommandID)` 画外圆角、内部每界仅一条 1px 共用分隔线的紧凑相连按钮组；`active` 项用强调柔底高亮，每段命令由 `host.HashID(group,uint64(tab.Command))` 注册。

### 导航壳与容器

- `NavItem{Command, Group, Label, Icon, DrawIcon, Badge, Disabled}` 与 `SideNav{Collapsed, scroll}`：`Width(f)` 给推荐宽度（展开 `f.Px(200)`、折叠 `f.Px(56)`）；`Draw(f,id,toggleCmd,scrollCmd,r,items,active,feedback)` 画分组标题、`Theme.AccentSoft` 选中底 + 左侧 3px 圆角指示条、右侧 `Badge` 与纵滚 `ScrollView`（`Wheel`/`Drag` 方法转发）。仅顶部保留一个折叠按钮，折叠后居中。按钮使用 `toggleCmd`，在 `Activate` 调 `Handle(cmd,toggleCmd)`/`Toggle()`；展开态保留图标并为右侧徽章留出间距，折叠态居中图标并用传入的 `Feedback.Tooltip` 注册完整 `Label`（调用方随后 `Feedback.Draw`）。`NavRail` 是 `SideNav` 的别名。
- `Drawer{Open, Title, Width, scroll, ContentHeight}` 必须作为 **View.Draw 末尾的顶层客户端图层** 绘制，不要放进 `host.OpenOverlay`（其只支持纯自绘，不能挂原生 Edit）。`Draw(f,id,closeCmd,bounds,body)` 用 `f.FillAlpha` 压暗，先登记全屏 dismiss Hit（`closeCmd`）再给面板登记阻挡 Hit；右侧实色面板宽 `min(f.Px(Width<=0?420:Width), boundsW-f.Px(48))`，有标题栏、右上 `×` 与带 `ScrollView` 的内容区，`body(f, content, viewport)` 用 `TextFieldIn(...,viewport)` 可挂原生 Edit/KeyValueEditor。Open 时调用方把底层 `TextFieldIn` 的 viewport 置空以防穿模。`HandleKey(ev)` 对 Esc 置 Open=false，供 KeyView 返回值；`Wheel`/`Drag`/`ScrollCommand(id)` 支持滚动条。
- `Crumb{Command, Label}` 与 `Breadcrumb`：`Draw(f,id,r,crumbs,moreCmd)` 以 `>` 横向流式排版，末级用 `FontBodyBold` 且不可点，其余层级悬停高亮并手型；放不下时保留首项及末尾 1–2 项，中间进入 `overflow []MenuItem`，`…` 以 `moreID` 登记 `moreCmd`；在 `Activate` 收到 `moreCmd` 时调用 `OpenMore(w)` 经 `OpenMenu` 弹出被折叠路径。普通层级直接用其 `Command` 命中。
- `CommandItem{Command, Title, Category, Shortcut}` 与 `CommandPalette{Open, Search, selected, scroll, filtered}`：同样必须作为 **View.Draw 末尾顶层客户端图层**（不能 OpenOverlay）。`Show()` 清空 `Search.Value`、复位并 `Search.RequestFocus()`；`Close()` 关闭。`Draw(f,id,submitCmd,cancelCmd,r,items)` 画 `FillAlpha` 遮罩+顶部居中圆角卡+真实 `TextFieldIn` 搜索框，绑定 `Search.Submit=submitCmd`/`Search.Cancel=cancelCmd`，结果列表按可视区虚拟化并显示右侧 `Shortcut`。过滤为大小写不敏感 `Title`/`Category` 子串或子序列。`SelectedItem()`/`Submit()`（Enter 的 `Search.Submit` 在 Activate 调 Submit 执行并关）、`Move(delta)`、`HandleKey(ev) (host.CommandID,bool)`（↑↓/Esc/Enter fallback）、`Wheel`/`Drag`/`ScrollCommand(id)`。

命令面板的搜索框会开启 `Edit.Navigate`。视图可以这样接收上下键并处理选中的命令。搜索框的回车和取消仍通过 `Activate` 中对应的提交和取消命令处理。

```go
func (v *view) Key(w *host.Window, key host.KeyEvent) bool {
    cmd, handled := v.palette.HandleKey(key)
    if handled && cmd != 0 {
        v.execute(w, cmd)
    }
    return handled
}
```

- `StepState` 提供 `StepPending`/`StepActive`/`StepDone`/`StepError`；`Step{Title,Subtitle,State,Command}` 与 `Stepper{Steps}` 的 `Draw(f,id,r)` 画圆形编号/√/× 徽章、连接线与标题副标题，只有 `StepDone && Command != 0` 的步骤可点击回退。`Card(f,r,title,subtitle,headerAction) gfx.Rect` 画 `Panel` 外壳、标题/副标题、可选右侧 `headerAction(slot)` 槽位与 1px 分隔线，返回扣除内边距后的 `body` 矩形直接交给内部控件/`Layout`。

### 加载、气泡与图表

- 动画红线：动效只用 `time.Now()` 计算相位，且仅在本帧实际绘制时调用一次 `f.WakeAt(now.Add(33*time.Millisecond))`，不启动 goroutine/ticker，不再绘制即无唤醒。`Spinner(f,r,color)` 画 SDF 抗锯齿旋转点环；`spinnerAt(f,r,color,phase)` 是确定性相位入口。`IndeterminateProgress(f,r)` 画圆角底轨 + 在 `Frame.WithClip` 内滑动的强调色指示段（不越界）。`SkeletonRect(f,r,radius)` 与 `SkeletonLines(f,r,lines)` 为静态低对比占位（末行 65% 宽）。`Style` 新增 `Loading` 位：`Button(..., Primary|Loading)` 不调用 Hit/Cursor，返回零 State（点击不触发），柔化底色并在文案左侧画迷你 Spinner。
- `Popover{Width, Height, DrawContent, Initial}` 与 `OpenPopover(w,anchor,p) bool`：经 `host.OpenOverlay` 承载纯自绘内容，不能在其中挂原生 Edit。`DrawOverlay` 优先锚点下方左对齐（间距 `f.Px(6)`），下方空间不足向上翻转，左右钳制在客户区并留 `f.Px(4)` 边距，画圆角 `Panel`（1px 边框）与 `f.Px(12)` 内 padding 后以 `f.WithClip(card)` 调 `DrawContent(f, body)`；`Initial` 作为 OverlayFocus 命令。Esc 与点击外部由宿主关闭并恢复锚点焦点。
- `BarItem{Label, Value, Tone}` 与 `BarChart{Items, Horizontal, Max}` 的 `Draw(f,r)`：纵向/横向柱状图，`Max>0` 固定上限，否则自适应峰值（全零按 1），超过上限的柱夹到满格；4 段刻度网格、按 `Tone` 取语义色、顶部圆角柱、数值标签与分类标签；鼠标在 `f.Inside` 时按 `f.Pointer` 高亮对应柱并在图表顶部显示 `Label  Value` 读数，无额外 GDI。`GaugeRing(f,r,fraction,centerLabel,subLabel,tone)` 用 `Raster.Circle` 画底轨、自建 SDF 环形角度掩码经 `Raster.Composite`（复用 Raster scratch）画从 12 点顺时针扫掠的 `fraction∈[0,1]` 进度弧，环心居中 `centerLabel`（空时显示百分比）与 `subLabel`，支持 96–192 DPI。

### 结构视图

- `TreeTableNode{Key, Depth, Expanded, HasChild}` 以前序深度描述树；`TreeTableRows.CellText(key, column)` 按主键取文本。`TreeTable` 嵌入 `Table`（可用 `Selection`/`Selected`、`Offset`/`Visible`、`Horizontal`、`ScrollX`、`Resize(cols,id,x,start)`、`SelectRow(id, tt.Rows(), tt.Count(), ctrl, shift)`、`TSV`、`CellRect` 等）；`Reset(nodes) error` 校验并重建平坦可见索引，`Toggle(key) bool` 翻转有子节点并重建（`HasChild` 支持异步懒加载），`Count()`、`Node(id host.WidgetID) uint64`、`Rows() TableRows`、`Wheel(pt,delta)`。`Draw(f,id,cmd,toggleCmd,b,cols,src)` 复用 `Table.Draw` 表头/列宽拖拽/横向滚动/主键多选，首列用 PaintCell 画缩进 + chevron + 缩进文本，箭头用独立 `toggleCmd`（`Node` 可解析）和 `CursorHand` 命中。
- `PropKind` 为 `PropReadOnly`/`PropText`/`PropNumber`/`PropBool`/`PropSelect`；`Property{Key,Group,Label,Kind,TextValue,Edit,Number,Checked,Items,Disabled}` 稳定主键。`PropertyGrid{Properties,Split,SplitCommand,ScrollCommand,NumberDec,NumberInc}` 的 `Draw(f,id,cmd,b)` 在 `ScrollView` 内用 `Split.Draw(...,Horizontal)` 分标签/值两列（`Split.Fraction` 可拖），分组按序聚类、`ToggleGroup(group)` 折展（按组名保存，离屏保留，组从数据中移除后清理），逐行 `f.PushID(prop.Key)/PopID()` 隔离子控件；`Key(id)` 解析命中属性、`Group(id)` 解析组头，`OpenSelect(w,id)` 弹出 PropSelect 菜单，`SplitDrag(id,cmd,pt,start)`/`Wheel`/`ScrollDrag` 转发交互。`PropNumber` 用 `NumberDec`/`NumberInc` 命令（零时按 cmd+1/+2）。
- `CardGrid{MinCardWidth,CardHeight,Gap,Offset,bar,view,cols}`：`MinCardWidth/CardHeight/Gap` 默认 240/132/12 逻辑像素；`Draw(f,id,cmd,r,total,drawCard)` 按可用宽度算 `cols=max(1,(viewW+gap)/(minW+gap))` 与均匀卡宽，内容超视口时让出 `f.Px(12)` 滚动条并重算；只对 `VisibleRange(total)` 的 `[first,end)` 调 `drawCard(index,cardRect)`（10 万卡仅画可见部分）。`Cols()`、`VisibleRange(total)`、`Wheel(pt,delta)`、`Drag(y,start)`、`EnsureVisible(index)` 按物理像素 `Offset` 工作。

### 日志与差异视图

`DiffView.Reset(lines)` 重建差异段索引。直接替换底层切片或改变长度也会使缓存失效。**在同一底层数组内原地改写 Op 后，调用 `v.Reset(v.Lines)`**，避免导航和高亮读取旧索引。

- 日志和差异视图初始都没有选区。`SetSelection(0, 0)` 显式选择第一行，`SetSelection(-1, -1)` 清除选择。无选区时 `SelectedText` 返回空串，首次 Shift 单击只选择当前行。仍可使用大于零的行号初始化 `Anchor` 和 `Active`。
- 两个视图的 `Draw` 传入 `cmd=0` 时仅展示，行和滚动条都不会登记命中。启用交互后，在 `DragView.Drag` 里返回 `view.IsScrollBar(id) && view.Drag(pt.Y, start)`，在 `Activate` 中调用 `view.Click(id, w.Activation().Shift)`。按下滑块时即使位置未变，`Drag` 也会返回 true 来接管拖拽。完整交互见 [Gallery 日志与差异](../examples/gallery/text_windows.go)。
- `LogLevel` 为 `LogInfo`/`LogDebug`/`LogWarn`/`LogError`；`LogEntry{Time,Level,Text}`，`LogSource.Len()/At(index)` 按索引延迟取行。`LogView{Follow,ShowLineNo,Highlight,Offset,OffsetX,Anchor,Active,bar,view,visible,wheel}` 的 `Draw(f,id,cmd,b,src)` 用 `gfx.FontMono` 仅经 `ListRange` 读取可见行：可选行号沟槽、时间、`INF`/`DBG`/`WRN`/`ERR` 级别短标（主题语义色）、正文和 `Highlight` 所有不区分大小写命中的柔和背景块。`Follow` 在新日志到达时贴底；`Wheel(pt,delta)` 向上滚即把 `Follow=false`，滚回末屏或 `ScrollToBottom()` 恢复；`Drag(y,start)` 滚条、`Click(id,shift)` 单击/Shift 连选，`SelectedText(src)` 用换行连接选中 `Text`，`Key(host.KeyEvent)` 支持 ↑↓/PageUp/PageDown/Home/End。
- `DiffOp` 为 `DiffEqual`/`DiffInsert`/`DiffDelete`/`DiffModify`；`DiffLine{Op,LeftNo,RightNo,LeftText,RightText}`（`<=0` 行号为空占位）；`DiffMode` 为 `DiffSideBySide`/`DiffUnified`。`ComputeDiff(left,right) []DiffLine` 做纯 Go 行级 LCS：先裁剪公共前后缀，仅在中段按 `diffMaxCells` 上限 DP，超出 guard 回退线性删+增；随后把紧邻连续删+增自动配对成 `DiffModify`。`DiffView{Lines,Mode,Offset,OffsetX,Anchor,Active,...}` 的 `Draw(f,id,cmd,b)` 支持双栏（共用同一垂直 Offset、中间 1px 线、删 `DangerBg`/增 `SuccessBg`/改 `WarningBg`、左右行号）与统一单栏（`-`/`+`/` ` 前缀；改行 `~` 左右连写）；`HunkCount()/NextHunk()/PrevHunk()` 对非 Equal 连续块循环跳转并把目标块滚到靠上、左缘以 Accent 标示；`Wheel`/`Drag`/`Click`/`SelectedText`/`Reset` 和横向 `OffsetX` 查看长行。

### 模态选择与目录

`widget.OpenMessage(owner,title,text,buttons,choose)` 接受一至三个按钮。建议取消放在首位，主操作放在末位。点击按钮时回调参数为从零开始的按钮序号。`widget.OpenDatePicker(owner,initial,clock,choose)` 以初始值时区显示日历，零值表示现在。开启 clock 可选小时和分钟，关闭时返回当地零点。仅应用时交付结果。两个弹窗均沿用宿主消息循环，Esc 或关闭键不回调。消息框按正文测量高度，短文本直接绘制，超高或不可折行的超宽正文使用可滚动、可复制的只读输入框。所有模态窗保留 1 个物理像素的主题边框，系统阴影遵循 Windows 设置。

`w.ChooseFolder(title)` 返回文件系统目录路径、确认标志和错误。优先使用 IFileDialog 选择已有文件系统目录。仅在 COM 不可用或创建失败时改用 SHBrowseForFolderW，后者受 MAX_PATH 限制。取消 IFileDialog 不再弹出其他窗口。

### 文件多选与外部窗口

在 UI 线程的交互命令中调用，避免在绘制期间打开选窗。单选或选目录取消返回 `("", false, nil)`，多选取消返回 `(nil, false, nil)`。单个 Window 同时只允许一次选窗，期间收到的关窗请求延后到选窗返回后处理。

```go
paths, ok, err := w.ChooseFiles(host.FileDialog{
    Title: "选择上传文件", Directory: downloadDir,
    Filters: []host.FileFilter{{Name: "所有文件", Pattern: "*.*"}},
})
```

多选仅用于打开已有文件，`Save: true` 会返回错误。成功时 paths 按系统返回顺序包含一个或多个完整路径。所选路径总长超出 32768 个 UTF-16 码元（含分隔和终止符）时返回 0x3003 错误，请分批选择。

已有 Win32 窗口可调用 `host.ChooseFileForOwner(hwnd, options)`、`host.ChooseFilesForOwner(hwnd, options)` 或 `host.ChooseFolderForOwner(hwnd, title)`。必须在拥有该 HWND 的 UI 线程上调用，宿主负责防重入并在选窗返回前保持窗口有效。存在 `WINUI_CHECK_DESKTOP` 时所有入口直接返回错误，不会显示系统选窗。

### 文件类型与默认后缀

```go
path, confirmed, err := w.ChooseFile(host.FileDialog{
    Save: true, Name: "查询", DefaultExt: ".sql",
    Filters: []host.FileFilter{
        {Name: "脚本和文本", Pattern: "*.sql;*.txt"},
        {Name: "所有文件", Pattern: "*.*"},
    },
})
```

`Filters` 留空沿用系统默认行为，提供列表时默认选中首项。名称和模式不能为空或仅含空白。用分号分隔多个模式。`DefaultExt` 可写成 `sql` 或 `.sql`，由系统在用户未指定后缀时使用。留空、单点或通配符 `*` 均不添加默认后缀。过滤项和后缀均禁止内嵌 NUL。保存时默认询问是否覆盖。业务自行确认覆盖时才设置 `NoOverwritePrompt: true`。该选项仅关闭系统提示，写入前仍需自行校验目标。先检查 err，再根据 confirmed 判断是否使用 path。

## 绘图与资源

- 使用窗口 Theme 的语义颜色。gfx.Rect 的 Left、Top、Right、Bottom 与 gfx.Point 的 X、Y 均为 int32 物理像素，右边和下边不包含在命中区域内。Color 以 RGB 表示，调用 Windows API 时通过 ColorRef 转换。无需导入内部 win32 包。
- Frame.Text 使用字体角色。独立测量可使用 FontSet.Font 返回的 Font 和 MeasureText。用 `Font.WrappedSize(dc, text, width)` 测量折行后的宽、高，无法折行的长单词可能超过可用宽度。字体质量变化时重建字体集，使用 Regular 或 Bold。窗口以外创建的字体、图标缓存、Raster、Surface 由创建者按 [资源规范](UI_DESIGN_SPEC.md) 释放。
- NewDIB 支持像素访问。先检查返回值，GDI 写入后调用 Flush 再读 Pixels。Surface.DC、Bitmap、Width、Height 描述当前表面。Present 拷贝脏区，Blend 使用预乘透明度。Close 后不可持有像素切片或句柄。NewCompatible 仅作设备相关绘制。Window.Snapshot 复制窗口帧，包含托管 Edit，第三方子窗需自行绘制。
- 局部半透明使用 `gfx.Raster.FillAlpha(dc, rect, color, alpha)` 和 `RoundedAlpha(dc, rect, radius, color, alpha)`；`Frame.FillAlpha` 会先裁剪到 Bounds。alpha 0 不绘制、255 走原实色路径、1..254 经 AlphaBlend 混合；圆角矩形按互不重叠的角块与条带绘制，内部像素不会因重叠出现暗缝。`widget.PanelAlpha(f, r, radius, edge, fill, alpha)` 提供同样的单像素描边面板。Raster 暂存位图按请求尺寸分配，小图块可在 64 KiB 内合并宽高，单块上限 16,777,216 像素；Composite/FillArea 的超预算请求自动分条/分块，不截断渐变或裁剪。大于 64 KiB 的暂存位图连续 16 次只用到至多四分之一面积时尝试缩容。首次缩容后，对大小图混合负载再等 250 ms，避免每帧反复创建位图。窗口隐藏或最小化约 2 秒后释放主 DIB、Raster 与图标缓存。此后快照只临时重绘，最小化时沿用最近的正常客户区尺寸。
- `gfx.Raster.WithMask(w, h, draw func([]byte)) bool` 提供窗口本地复用的临时覆盖率掩码：进入回调前清零，作用域仅在回调期间，不得保存切片；嵌套回调获得独立缓冲不别名，超过 1 MiB 的请求回退临时分配。无效尺寸或 nil 回调返回 false。GaugeRing、Spinner、RoundedAlpha、alphaRing 等按面积生成的覆盖掩码通过它复用。
- `Frame.WithClip(r, paint)` 可嵌套地同时收窄 GDI 绘制、Hit 与 Edit/MountChild 的视口交集，`paint` 始终执行以保留已挂载的原生子窗，退出（含 panic）必恢复 DC 状态与 clip；空交集也不会误销毁滚出视口的 Edit。
- `gfx.NewImage(image.Image)` 将任意标准库图像（调用方可用 image/png、image/jpeg、image/gif 解码）转为预乘 BGRA 的 32 位 top-down DIB，`Width`/`Height`/`Draw(dc,dst)` 支持透明与缩放，`Close` 释放 GDI 句柄；`Frame.Image(r,img)` 会裁剪到当前可见客户区。
- 整窗透明度用 `host.Options.Opacity` 或 UI 线程的 `Window.SetOpacity(alpha)`，`Window.Opacity()` 返回当前生效值。0 与 255 都表示完全不透明（零值安全），1..254 为半透明，交互界面建议不低于 128；原生子窗随窗口一起半透明。0/255 会移除 `WS_EX_LAYERED` 恢复普通窗口；关闭后 SetOpacity 返回 false。OpenModal 默认不透明，除非显式设置 Options.Opacity。
- 用 `host.Options.Backdrop` 或 UI 线程的 `Window.SetBackdrop(kind)` 请求 `BackdropNone`（实色）、`BackdropMica` 或 `BackdropAcrylic`。`Window.Backdrop()` 返回请求值。`SetBackdrop` 的返回值、`Window.EffectiveBackdrop()` 和 `Frame.Backdrop()` 表示实际生效的材质。绘制状态提示时请直接读取当前帧，主题或系统合成变化可能使结果改变。
- Win11 22H2+ 优先使用系统材质。Win10 1803+ 上如需使用旧版接口，Mica 退为普通模糊并报告 `host.BackdropBlur`。它只用于表示结果，不能作为请求。Win7、合成关闭或材质无法应用时，窗口使用 `BackdropNone`。玻璃生效时请保留需要透底的区域，框架维护文字和实色区域的 Alpha，Snapshot 按 PageCanvas 合成预览。
- `host.Options.BackdropTint` 指定标题栏与客户区底色 PageCanvas 的不透明度，不影响文字、控件和整窗不透明度。1–255 为指定值，255 完全覆盖材质。0 使用材质默认值，原生 Mica 和 Acrylic 不染色，普通模糊则使用深色 168、浅色 112。框架保留原配置，恢复原生 Mica 时自动撤掉保护底色。Gallery 对 Acrylic 显式设置深色 168、浅色 112。
- 在 UI 线程用 `Window.SetBackdropTint(alpha)` 更新配置。`Window.BackdropTint()` 在普通模糊下返回解析后的底色值，其他情况下返回配置值。材质生效且实际底色发生变化时请求重绘，实色窗口只记录配置。
- 测试可用 `uitest.StableHandleBaseline` 传入进程级 GDI、USER 计数函数。只在预热后、正式测量前等待基线稳定。3 秒内无法收敛时返回错误，测量后直接读取计数，禁止重试到通过。
- 完整用法见 [控件展示](../examples/gallery)、[离屏绘图](../examples/hello/main_windows.go)、[多窗口资源监控](../examples/monitor) 与 [离线工单](../examples/controls/main_windows.go)。自动化验收入口见 [本地打包](RELEASE.md)。
