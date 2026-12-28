# WinUI 接入指南

从 [README 的可运行窗口](../README.md#接入其他项目) 开始。发布前按本地路径 replace 引用整个模块。消费项目只导入 `github.com/soldors/winui/gfx`、`host` 和 `widget`。完整类型和函数签名见 [公开声明](REFERENCE.md)。可在模块根目录用 `go doc -all ./host` 查看原始注释。

## 一次窗口的生命周期

1. 在主 goroutine 调用 `host.Run`。启动回调在固定线程执行，通过 `App.Open` 创建一个或多个窗口。Options 的宽高和最小尺寸使用 96 DPI 逻辑像素。最后一个窗口销毁后退出消息循环。启动回调返回错误会清理已打开的窗口。
2. 每个窗口分配一个实现 `host.View` 的实例。持久状态存于实例，`Draw` 只绘制和登记控件。只在当前帧使用 Frame、DC、Fonts、Raster 和 Icons。Bounds 是标题栏下方的物理客户区。用 `f.Px` 换算尺寸，避免二次缩放。
3. 用 `f.ID(localKey)` 生成非零控件标识。循环时以模型键配合 PushID / PopID 或 HashID 分组。同帧标识不能重复。CommandID 可以由多行共享。按下和松开匹配后宿主调用 Activate，处理完成会触发重绘。
4. 从后台线程只调用 Window.Post 和 Done。Post 返回 false 表示队列满或已关闭。生产者应合并更新或限速，Done 关闭后停止。过期投递需要核对请求代次。窗口关闭时未执行的回调会丢弃。不可在 UI 线程等待依赖 Post 的后台任务。
5. 切换主题用 SetTheme。OpenModal 只禁用所属窗口，沿用同一消息循环。Close 异步请求关闭。关闭按钮、Esc、所有者先关闭均须允许用户放弃草稿。参考 [备注编辑器](../examples/controls/note_windows.go)。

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
| 文件选择 | 在 UI 线程调用 ChooseFile。返回路径、确认标志和错误。取消时路径为空且无错误。Save 只请求文件名和覆盖确认，调用方负责 I/O。 |
| 剪贴板 | CopyText 或 ReadText 先返回提交错误。提交成功后，在窗口存活时通过回调交付结果。每窗最多一个请求，打开争用逐步退避，写入步骤不重试。超时后实际传输可能仍在结束，避免盲目重发。标准 GUI 测试拒绝使用共享剪贴板或交互文件选窗。 |

## 绘图与资源

- 使用窗口 Theme 的语义颜色。gfx.Rect 的 Left、Top、Right、Bottom 与 gfx.Point 的 X、Y 均为 int32 物理像素，右边和下边不包含在命中区域内。Color 以 RGB 表示，调用 Windows API 时通过 ColorRef 转换。无需导入内部 win32 包。
- Frame.Text 使用字体角色。独立测量可使用 FontSet.Font 返回的 Font 和 MeasureText。字体质量变化时重建字体集，使用 Regular 或 Bold。窗口以外创建的字体、图标缓存、Raster、Surface 由创建者按 [资源规范](UI_DESIGN_SPEC.md) 释放。
- NewDIB 支持像素访问。先检查返回值，GDI 写入后调用 Flush 再读 Pixels。Surface.DC、Bitmap、Width、Height 描述当前表面。Present 拷贝脏区，Blend 使用预乘透明度。Close 后不可持有像素切片或句柄。NewCompatible 仅作设备相关绘制。Window.Snapshot 复制窗口帧，包含托管 Edit，第三方子窗需自行绘制。
- 完整用法见 [离屏绘图](../examples/hello/main_windows.go)、[多窗口资源监控](../examples/monitor) 与 [离线工单](../examples/controls/main_windows.go)。自动化验收入口见 [本地打包](RELEASE.md)。
