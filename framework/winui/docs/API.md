# WinUI 接入指南

从 [README 的可运行窗口](../README.md#接入其他项目) 开始。发布前按本地路径 replace 引用整个模块。消费项目只导入 `github.com/soldors/winui/gfx`、`host` 和 `widget`。完整类型和函数签名见 [公开声明](REFERENCE.md)。可在模块根目录用 `go doc -all ./host` 查看原始注释。

## 一次窗口的生命周期

1. 在主 goroutine 调用 `host.Run`。启动回调在固定线程执行，通过 `App.Open` 创建一个或多个窗口。Options 的宽高和最小尺寸使用 96 DPI 逻辑像素。最后一个窗口销毁后退出消息循环。启动回调返回错误会清理已打开的窗口。
2. 每个窗口分配一个实现 `host.View` 的实例。持久状态存于实例，`Draw` 只绘制和登记控件。只在当前帧使用 Frame、DC、Fonts、Raster 和 Icons。Bounds 是标题栏下方的物理客户区。用 `f.Px` 换算尺寸，避免二次缩放。
3. 用 `f.ID(localKey)` 生成非零控件标识。循环时以模型键配合 PushID / PopID 或 HashID 分组。同帧标识不能重复。CommandID 可以由多行共享。按下和松开匹配后宿主调用 Activate，处理完成会触发重绘。
4. 从后台线程只调用 Window.Post 和 Done。Post 返回 false 表示队列满或已关闭。生产者应合并更新或限速，Done 关闭后停止。过期投递需要核对请求代次。窗口关闭时未执行的回调会丢弃。不可在 UI 线程等待依赖 Post 的后台任务。
5. 切换主题用 SetTheme。OpenModal 只禁用所属窗口，沿用同一消息循环。通过 App.Open 或 Window.OpenModal 创建的窗口由 Close 异步请求关闭。关闭按钮、Esc、所有者先关闭均须允许用户放弃草稿。参考 [备注编辑器](../examples/controls/note_windows.go)。

## 布局和输入

| 需求 | 调用与约束 |
| --- | --- |
| 混合固定和弹性尺寸 | Layout 传物理边界、逻辑间距、Track.Min 与 Grow。使用返回的矩形，重用切片前确认旧帧不再持有它。 |
| 拖动 | 实现 DragView，仅在匹配分隔条、列分隔线或滚动条命令时返回 true。start 表示重新抓取，捕获丢失后可能没有结束回调。Split、Table、ScrollBar 各自保持独立状态。 |
| 列表与树 | ListRange 返回半开区间，仅含完整行。Table 按视口请求 RowKey 和 CellText，列宽和排序由调用方管理。Tree.Reset 需要根深度为零的前序数组，子层最多加一。Toggle 仅改变有子项的节点。 |
| 滚轮 | WheelView 收到物理客户区坐标与有符号增量。每 120 单位一格，应累计不足一格的余量。打开菜单时由浮层接收导航。 |
| 表单 | Button、Select、Radio、CheckBox 和 Switch 返回 State，使用 Activate 改变业务状态。Progress 接受 0 到 1 的比例。TextField 每帧传同一个 Edit 指针，检查返回错误。组合输入完成后读取 Value。 |
| 自定义子窗 | NativeChild.Create 返回初始隐藏、父子关系正确的 HWND。Layout 在布局变化时接收 DPI 和 Theme。Frame.MountChild 逐帧登记并指定裁剪视口。实例按所属窗口持有，卸载后不再使用原 HWND。 |
| 多标签 | 短列表用 Tabs。可关闭页面用 TabBar，分别分配选择、关闭、前翻和后翻命令，调用 Handle。页面数据与页面生命周期由业务维护，有未保存数据时可先拦截关闭命令。 |
| 溢出和右键 | 用 Toolbar.Draw 登记普通命令。在“更多”的 Activate 调用 OpenMore。右键采用 ContextView，传给 OpenContextMenu 的点已换算到客户区。菜单命令非零且各不相同。 |
| 消息 | 每个视图持有 Feedback，先用 Tooltip 标记区域，最后一次调用 Draw。Toast 接受错误标志。遮挡原生子窗时保留编辑焦点。自定义交互浮层使用 OpenOverlay，按需实现 OverlayFocus 和 OverlayNavigator。 |
| 文件选择 | 在 UI 线程调用 ChooseFile、ChooseFiles 或 ChooseFolder，分别选择单个文件、多个文件或一个目录。调用方负责 I/O。 |
| 剪贴板 | CopyText 或 ReadText 先返回提交错误。提交成功后，在窗口存活时通过回调交付结果。每窗最多一个请求，打开争用逐步退避，写入步骤不重试。超时后实际传输可能仍在结束，避免盲目重发。标准 GUI 测试拒绝使用共享剪贴板或交互文件选窗。 |

### 输入框与回车

单行输入框的中文及混排占位提示复用当前窗口的正文字体与中文回退字体。设置 `host.Edit{Submit: applySettings}` 后，按回车先同步 `Value`，再以输入框的 WidgetID 和指定命令调用 `View.Activate`。默认值 0 不提交。输入法组合时回车由 IME 处理。所属窗口有模态子窗、文件选窗或浮层时暂停提交。应用逻辑负责校验和决定是否关闭弹窗。

单行编辑默认按 Esc 清空内容，在模态窗口中默认关闭弹窗。可通过 `Cancel` 指定 Esc 命令。输入法组合过程中第一次 Esc 仅取消组合。只读框和多行框在普通窗口按 Esc 不清空。模式切换会重建原生控件，保留已提交的文本，选区和撤销历史会重置。

- `Multiline` 启用自动折行、垂直滚动和回车换行。内容以 CRLF 保存，不能同时配置 `Password` 或非零 `Submit`。
- `ReadOnly` 禁止用户改写，仍可选中文本。`Password` 只遮罩显示，`Value` 仍是明文，避免写入日志或持久化。
- `widget.ValidateForm(fields)` 依次更新每项 `Field.Err`，下一帧聚焦首个无效输入框。可选空项跳过自定义校验。十进制范围校验用 `NumberRange(min,max)`。
- 整数步进用 `NumberEdit{Min:1, Max:10, Step:1}`。传递独立的减少和增加命令给 `Draw`，在 `Activate` 中调用 `Adjust(false)` 或 `Adjust(true)`。将 `&n.Edit` 和 `n.Validate` 注册到表单，输入中间态允许不完整文本，提交时统一校验。
- `ComboBox.Draw` 将回车和下拉按钮绑定到同一命令。收到命令调用 `Open(w,items)` 按输入内容做不区分大小写的子串筛选，选中后用 `Choose(items,cmd)` 回填。保持组件实例稳定，保证命令号互不冲突。

### 表格与交互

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

普通点击替换选区，Ctrl 切换单行，Shift 按当前顺序选范围，Ctrl+Shift 追加范围。选择状态按主键保存。更换数据源时可主动调用 `Selection.Clear()`。窗口仅在派发命令期间提供本次 `Activation`，其中 `Point` 为客户区物理坐标。键盘激活时 `Pointer` 为假。

- 实现 `host.CopyView.Copy(w,id,cmd)` 接收自绘控件的 Ctrl+C。先核对焦点命令，再把 `table.TSV(src,total,cols,true)` 传给 `w.CopyText`。结果仅包括当前传入数据源中的已选行和可见列，按数据源顺序排列，最后一个参数控制是否带表头。原生输入框自行处理复制。
- 列设置使用 `Column.Hidden`、`MoveColumn`、`SaveColumns` 和 `RestoreColumns`，快照存储位置由调用方决定。表头分隔线拖动用 `Resize`。在布局调整模式用 `Reorder` 接管表头拖动，拖动期间不派发排序点击。
- 启用 `Horizontal` 后，`Frozen` 指定左侧冻结的可见列数。用逻辑像素设置 `ScrollX`，每帧按 `MaxScrollX` 限位。窄窗口会为滚动列留出空间。`PaintCell` 返回 true 时跳过默认文本绘制，绘制必须限制在传入的 `TableCell.Rect` 内。
- `TableView.Reset(src,total,keep,compare)` 在源或条件改变时建立索引，两个回调均接受原始行号。先筛选后稳定排序，可按多列比较。用 `Page(offset,limit)` 切页，传 `v.Len()` 和 `&v` 给表格。`Count()` 返回分页前的筛选条数。不要每帧重建索引。
- 远端分页由视图持有一个 `PageLoader`。在 UI 线程调用 `Load(w,offset,limit,fetch,apply)`，后台的 fetch 接受 context、偏移和页大小，返回从零索引的独立 TableRows、页内行数和错误。fetch 应响应取消，不能直接操作窗口。只有最新结果在 UI 线程触发 apply。在 UI 线程读取 `Loading()`。从请求被接受到结果交付前（含等待 UI 回调期间）返回 true，进入 apply 前、调用 Cancel 或窗口关闭后返回 false。再次加载会作废旧请求。网络访问、缓存策略和错误展示由业务层处理。

### 挂接已有 Win32 主窗

在拥有有效且已启用 HWND 的 UI 线程调用 `host.OpenOwnedModal(ownerHWND, options, view, onClose)`。调用立即返回，宿主继续在原线程分发所有窗口消息，后台任务仍可调用 `Window.Post`。请勿为此再启动 `host.Run`。无效、已禁用或跨线程的所有者会返回错误，打开失败时由调用方处理状态。

弹窗按所有者 DPI 和所在显示器工作区定位，仅禁用该所有者。Esc、标题栏关闭按钮和 `Window.Close` 都可关闭弹窗。外部挂接窗口在 UI 线程同步处理 Close，系统文件选择器打开时延迟到选择器返回。销毁时重新启用所有者，前台允许时恢复之前的焦点，清除路由与绘图资源后在 UI 线程回调 `onClose` 一次。调用方可在回调中释放视图状态。

自绘视图可实现 `host.KeyView` 的 `KeyDown(*host.Window, uint32) bool` 处理虚拟键，例如翻页与定位到末行。返回 true 消费按键并触发重绘。浮层与原生输入框优先处理键盘输入，输入法组合中的 Esc 不关闭窗口。

### 模态选择与目录

`widget.OpenMessage(owner,title,text,buttons,choose)` 接受一至三个按钮。建议取消放在首位，主操作放在末位。点击按钮时回调参数为从零开始的按钮序号。`widget.OpenDatePicker(owner,initial,clock,choose)` 以初始值时区显示日历，零值表示现在。开启 clock 可选小时和分钟，关闭时返回当地零点。仅应用时交付结果。两个弹窗均沿用宿主消息循环，Esc 或关闭键不回调。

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
- Frame.Text 使用字体角色。独立测量可使用 FontSet.Font 返回的 Font 和 MeasureText。字体质量变化时重建字体集，使用 Regular 或 Bold。窗口以外创建的字体、图标缓存、Raster、Surface 由创建者按 [资源规范](UI_DESIGN_SPEC.md) 释放。
- NewDIB 支持像素访问。先检查返回值，GDI 写入后调用 Flush 再读 Pixels。Surface.DC、Bitmap、Width、Height 描述当前表面。Present 拷贝脏区，Blend 使用预乘透明度。Close 后不可持有像素切片或句柄。NewCompatible 仅作设备相关绘制。Window.Snapshot 复制窗口帧，包含托管 Edit，第三方子窗需自行绘制。
- 完整用法见 [控件展示](../examples/gallery)、[离屏绘图](../examples/hello/main_windows.go)、[多窗口资源监控](../examples/monitor) 与 [离线工单](../examples/controls/main_windows.go)。自动化验收入口见 [本地打包](RELEASE.md)。
