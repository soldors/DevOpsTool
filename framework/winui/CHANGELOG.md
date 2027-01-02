# 变更记录

## 未发布

- 增加 Workbench 工作台模板、组件索引和独立项目开发指南，保留默认 Minimal 模板。
- 本地 RC2 候选演练支持独立仓库与嵌套模块，按 Git 原始内容核对源码包，分别记录两套 SDK、双架构、八个示例和模板验收结果。实机验证和公开发行审批单独记录。

- 新增零值可用的 `widget.Arranger` 通用布局系统：`Row`、`Column`、`Grid`、`Stack`、`SplitPane`，统一 DIP `Padding`/`Gap` 与 `CellSpec{Min,Max,Grow}`（含 Stack 竖向 `MinY/MaxY/GrowY` 与对齐）；按 `f.Px` 一次换算，支持权重分配、上限再分配、间隔与尺寸收缩、嵌套与动态 DPI，稳态行列纯几何零分配；复用现有 `Layout`/`Track`/`Split`/表格列，新增 `examples/layout` 与外部消费测试。详见 [LAYOUT.md](docs/LAYOUT.md)。
- 表格支持多列组合筛选、版本化布局、矩形 TSV 粘贴和批量填充。新增可选原子提交接口及有界撤销与重做历史。controls 示例的文件导出遵循筛选后的行顺序。
- 新增本地源码候选验证脚本，覆盖冻结 API 对照、摘要校验、离线模板、示例与两套工具链。独立模块内附冻结的测试基线。
- 新增可选的 `host.HoverDamageView`，支持悬停局部刷新。短文本尺寸按窗口字体集缓存，关闭或重建时释放。
- `TextView` 支持分批搜索长行、按逻辑行跳转、软折行、字符拖选及流式导出。`examples/textviewer` 支持在后台分页读取用户选中的本地 UTF-8 文件。
- 新增 `uitest` 视觉回归工具，支持布局、裁剪、文字和对比度检查，失败时可记录诊断图片与 JSON。

- 修复 `TextView` 查找稀疏文本时跨缓存提前回绕的问题。远处命中分批查找，支持取消和反向切换，使用 nil 窗口时通过 `StepSearchBatch` 继续导航。

- 新增 `scripts/stress-resources.ps1` 双架构资源长跑，覆盖不同 DPI、主题、模态窗口和隐藏回收。
- 新增可选的只读 UIA 根提供程序、语义快照和 `Window.IMECandidateBounds`。修复组合输入时关窗误写预编辑文本、浮层下 Tab 误提交以及失效节点保留焦点的问题。
- 新增 `TextView` 和 `BoundedLogSource`，支持有界追加、UTF-8 分片、增量搜索、跨缓存导航和流式选区输出。
- 新增多窗口布局保存与跨屏恢复接口。显示器或工作区变更后异步重检可见窗口，避免关窗按钮落到已断开的屏幕。

- 虚拟表格新增单元格双击/F2 编辑与会话：`CellEditor` 单原生 `host.Edit` 按稳定行列键与草稿 token 挂载，支持 Enter 校验提交、Esc 取消、Tab/Shift+Tab 到上下可编辑格（不越界、跳过不可编辑/隐藏列）、IME 与原生编辑快捷键优先，校验失败/失焦不写错行；`host.DragPressView` + `Window.PressInfo`/`DragOwner` 让系统双击在可编辑正文上不认领拖动并由同目标抬起激活一次，旧 `DragView` 保持。`host.Edit.Tab` 新增显式 Tab 命令路由，零值保留原顺序。
- 单元格模式新增键盘导航与百万行保护：`Table.Key`、`SelectAllCells`、`RevalidateCells` 支持方向键、Shift 延伸、Home/End 可见列边界、Ctrl+Home/End 全表首尾、PageUp/PageDown、Ctrl+A（仅读首尾行键、不调用 `CellText`、不建行键 map）、隐藏列/重排/冻结列/横向滚动与增量定位。拖选越出正文四边后通过 `Frame.WakeAt` 在 UI 线程按时间继续纵横滚动与端点推进；回视口、抬键、捕获丢失、失焦、外部换页、浮层/模态或关窗即停止，不扫描百万行。
- 大选区导出新增 `CellSelection.Export`（可取消、限频进度，旧 `Write` 复用同一实现）与后台 `CellExport`：不可变选区/列快照 + 调用方并发安全 `TableRows`，进度/Done 经 `Window.Post` 回 UI 线程，取消/关窗/过时代次不误报成功；文件导出通过同目录临时文件与原子重命名，失败/取消不留下半个目标文件。`examples/controls` 保留 4096 格并新增 4 MiB UTF-8 复制限额（写入中判定、386 乘法保护，超限提示走流式导出），示例新增稀疏单元格修改记录并保留行模式备注。
- `Raster.Line` 与 `Raster.Circle` 共用掩码缓存。超过 16 KiB 且不超过 1 MiB 的斜线掩码可在窗口内复用，减少图表重绘时的内存分配。
- 修复键值编辑器和属性表滚动后内容空白或点击错行。新增 `Frame.FocusedEditID()`，虚拟列表按稳定键保留焦点和输入法组合，快照排除离屏输入框。
- `DiffView` 缓存差异段，替换数据时释放旧索引。原地修改 `Op` 后需调用 `Reset`。大选区缩小、表格过滤和树表折叠后释放不再需要的存储。

- `gfx.Raster` 暂存位图改为按需分配并设 16,777,216 像素单块上限，Composite/FillArea 超预算自动分块；连续小负载缩容，窗口隐藏/最小化约 2 秒后回收 DIB/暂存/图标（Snapshot 仍可临时重绘）；新增作用域 `Raster.WithMask` 复用窗口本地覆盖率掩码，消除 GaugeRing、Spinner、RoundedAlpha、alphaRing 的每帧面积分配。
- 输入法组合时取消或卸载输入框会保留已提交内容。同帧切换输入焦点前先卸载旧控件。新增 `Edit.Monospace` 和多行占位提示。
- 新增 `Frame.ClipBounds()`。单元格拖选遵守嵌套裁剪，导出空数据源会清空旧选区，单列 CSV 保留空记录。

- 修复主题或合成状态切换后实色主窗漏恢复阴影的问题。相同状态的缩放复用已成功设置的阴影，策略或边距设置失败时允许重试。
- Mica 降级为普通模糊时，`EffectiveBackdrop()` 和 `Frame.Backdrop()` 返回只读结果 `BackdropBlur`。此时零配置使用深色 168、浅色 112 的保护底色，恢复原生 Mica 后自动清除。Gallery 直接显示当前帧状态。

- 新增 `Window.BackdropTint()` / `Window.SetBackdropTint(alpha)` 在 UI 线程运行时读取与调节材质底色着色，材质生效且变化时立即重绘，`BackdropNone` 下不触发多余重绘。Gallery 材质预设改为按材质与深浅主题差异化：云母 Mica 染色为 0 保留原生通透感，亚克力 Acrylic 深色 168、浅色 112 保证文字可读性。
- 非最大化顶层主窗口绘制一物理像素外框（激活态 `BorderStrong`、失焦态 `Border`），并在非玻璃材质下通过 1px 非客户区扩展请求 DWM 原生投影；最大化时隐藏边框与 1px 投影，玻璃材质保留全窗系统框，Win7 经典主题、关闭合成的远程桌面与隔离测试桌面静默降级。主窗口类保持不含 `CS_DROPSHADOW`。
- 虚拟表格新增可选矩形单元格选区与流式导出：调用方持有零值 `CellSelection` 并通过 `Table.CellSelection` 指针启用，`nil` 保持原行选择、Ctrl/Shift 多选、编辑与 `Table.TSV` 语义不变。选区仅按稳定非零行列键保存单个矩形锚点/活动端点（常数空间，不复用 `RowSelection.keys`），支持单击、Shift+单击、四方向鼠标拖动与越界边缘钳制，不抢占表头排序/调宽/重排或滚动条；提供 `Clear`/`Active`/`Anchor`/`Endpoint`/`Size`、`SelectCellAt`（物理点选中/延伸）、`DragCells`（`DragView` 转发）、数据或列变化时显式调用的 `Revalidate`（端点缺失安全清空），以及对 `io.Writer` 流式输出 TSV/CSV（可选表头、CRLF、保留原始文本、`Write` 前自动重校验、返回 writer 错误、不操作剪贴板）的 `Write` 与 `ExportTSV`/`ExportCSV`。`examples/controls` 提供行/单元格模式切换与小选区异步复制（上限 4096 格保护、失败回报）。
- 模态窗统一绘制主题边框并请求系统阴影。OpenMessage 按正文自适应高度，只在溢出时挂载只读输入框。新增 Font.WrappedSize 测量折行范围。
- 新增 Options.BackdropTint，按当前主题为玻璃背景着色。侧栏只保留顶部折叠按钮，折叠后居中。
- Gallery 默认和窄窗口均显示五个色块，整窗不透明度下限提高到约 50%。校验失败自动定位到首个错误字段，切页清除旧提示。
- 补充原生输入框聚焦时的首帧提示测试。滚动测试在句柄计数稳定后才开始测量，保留 GDI 与 USER 零增长要求。

- 修复窗口大小图标槽位和背景材质调用的指针生命周期。`Frame.TextWrapped` 为折行正文保留字体回退、视口裁剪和材质透明度。
- 修复控件自动派生命令号为零、日志和差异视图只读模式出现滚动条时崩溃的问题。两种视图默认无选区，显式选择首行请使用 `SetSelection(0, 0)`。新增 `IsScrollBar` 区分正文与滑块，按下滑块即可接管拖动。
- 修复展开导航的图标与徽章布局，标签输入框紧跟已显示的标签或溢出计数。Gallery 新增“日志与差异”页。

- 新增 `host.OpenOwnedModal`，在现有 Win32 UI 线程挂接模态窗口，管理所有者禁用、关闭还焦与销毁回调。此类窗口的 Close 默认同步处理。
- 合并键盘事件接口。保留 KeyDown 的预处理顺序，原先显式引用旧接口的代码使用 `host.KeyDownView`。新增的 `host.KeyView.Key` 接收修饰键，`Edit.Navigate` 允许命令面板搜索框转交上下方向键。
- 修复托盘注册失败、图标句柄失效、单击重复派发、隐藏后丢失最大化状态及 Alt 快捷键遗漏。修复材质文字和图片裁剪、分页溢出和日志 Unicode 高亮偏移。

- 新增 `Window.ChooseFiles` 和外部 HWND 入口 `ChooseFileForOwner`、`ChooseFilesForOwner`、`ChooseFolderForOwner`。目录选择优先 IFileDialog，保留旧版 Shell 回退。隔离测试桌面拒绝全部交互式选窗。
- 保存文件可用 `FileDialog.NoOverwritePrompt` 关闭系统覆盖提示。默认后缀 `*` 不再追加到文件名。多选超过缓冲区时返回可识别的 0x3003 错误。
- 新增 `PageLoader.Loading()`，在 UI 线程查询当前页请求是否仍在等待交付。
- 新增两大高性能专业文本视图：`LogView`/`LogLevel`/`LogEntry`/`LogSource`（20 万行仅读可见行、等宽字体+行号+时间+级别短标、关键字背景高亮、Follow 吸底/上滚暂停/回底恢复、Click/Shift 连选 `SelectedText`、KeyView 导航）与 `DiffView`/`DiffLine`/`ComputeDiff`（前后缀裁剪+受限 LCS 大文本保护、相邻删增自动 DiffModify、双栏/统一模式、HunkCount/NextHunk/PrevHunk 循环、Wheel/Drag/选中复制）；新增两项双架构测试。

- 新增三大专业结构视图：`TreeTable`（`TreeTableNode`/`TreeTableRows`、平坦可见索引、首列缩进+独立 toggle 热区、复用 Table 头/Resize/横向/RowSelection）、`PropertyGrid`（分组折叠、Split 标签列拖宽、PropReadOnly/Text/Number/Bool/Select、PushID(prop.Key) 子 Edit 裁剪）、`CardGrid`（响应式 cols、虚拟可见区间回调、Wheel/Drag/EnsureVisible）；新增三项双架构测试。

- 新增加载与看板图表控件：`Spinner`/`spinnerAt`、`IndeterminateProgress`、`SkeletonRect`/`SkeletonLines` 与 `Style.Loading` 的 `Button` 加载态（`WakeAt` 33ms 相位、无 goroutine、点击禁用）；`Popover`/`OpenPopover`（锚点翻转/钳制、圆角卡片、WithClip、宿主关闭还与焦点）；`BarItem`/`BarChart`（纵横向、自适应/固定峰值、刻度、悬停读数）与 `GaugeRing`（SDF 环形弧、中心标签、DPI）；新增三项双架构测试。

- 新增应用导航壳与容器组件：`SideNav`/`NavRail`（200/56 展开折叠、分组、3px 选中条、Badge、折叠 Tooltip、ScrollView）、顶层 `Drawer`（FillAlpha 遮罩、全屏 dismiss Hit 防穿透、右面板+标题栏+×、内置 ScrollView、Esc）、`Breadcrumb`（流式省略与 overflow 菜单）、顶层 `CommandPalette`（真实 Edit 搜索、子串/子序列过滤、虚拟化列表、↑↓/Enter/Esc）、`Stepper` 四态与 `Card` 标题槽位/body；新增 5 项双架构测试。

- 新增表单与高频复合输入控件：`SearchBox`（放大镜/清空/`WakeAt` 无 goroutine 防抖、`Flush`/`Clear`）、`PathField`（`TextFieldIn` + 等高浏览按钮、`Browse`/`AcceptDrop`）、`MultiSelect`/`TagInput`（胶囊芯片、`+N` 溢出、带勾选菜单、小标签、去重与 `MaxTags`）、`DateRangePicker`/`DateRangeField`（四预设、两次点击自动纠正区间、高亮）、`KeyValueEditor`/`KeyValueRow`（稳定行 ID、逐行输入与增删）以及 `Link`/`ButtonGroup`；新增六项双架构测试。

- 新增后台 API 业务页高频控件：`widget.Tone` 与 `Badge`/`Alert`/`EmptyState`/`StatusBar`（语义令牌、折行正文、可关闭/可重试、默认省略）、`Pager`（1-based 分页状态、TotalPages/Offset/Clamp/Handle、Loading 防重复提交、窄窗自适应）、`Slider`（轨道/进度/圆钮、Drag 坐标映射与 Step 吸附、StepBy、禁用态）、`Section` 与 `SectionHeader` 折叠分组头；补齐 `PageLoader.Loading()`。Gallery 主题色板接入透明度 Slider、虚拟表格底部挂 Pager、消息页展示 Badge/Alert/EmptyState/StatusBar；新增三项双架构测试。

- 新增桌面特色能力：`host.DropView` 文件拖入（`DragAcceptFiles`/`WM_DROPFILES`/`DragFinish`）、`host.Tray` 系统托盘（`NewTray`/`SetTooltip`/`SetIconICO`/`Notify`/`Close`、TaskbarCreated 重建、detach 自动清理）与 `Window.Hide`/`Show`、`gfx.Image` 预乘 DIB 图像及 `Frame.Image`；新增三项双架构测试。

- 新增 `widget.ScrollView` 垂直滚动容器与 `widget.TextFieldIn`，支持轮/条拖拽、`EnsureVisible`、内容变短自动回弹；`host.Frame.WithClip` 用 GDI SaveDC/IntersectClipRect/RestoreDC 可嵌套裁剪绘制、Hit 与原生 Edit 的视口，滚出自动隐藏不销毁；Gallery 表单页接入长表单。

- 补齐 P0 宿主交互：`host.KeyView`/`KeyEvent` 通用键盘路由与 `win32.Alt`，`host.CloseView` 用户关窗拦截，`Frame.Cursor` 动态光标与 `WM_SETCURSOR`（Split/Table/Button 登记），窗口 `IconICO`、`TopMost`、`Placement` 及多屏工作区钳制/最大化。新增两项双架构测试。

- 新增可选系统背景材质 `host.Options.Backdrop`、`Window.SetBackdrop` / `Backdrop` / `EffectiveBackdrop`：Win11 22H2+ 用 `DWMWA_SYSTEMBACKDROP_TYPE` 支持 Mica/Acrylic，Win10 1803+ 用 `SetWindowCompositionAttribute` 模糊，Win7、DWM 关闭或桌面不支持材质时自动回退 `BackdropNone`。材质生效时维护 32 位 DIB Alpha 并修复 GDI 文字发虚，Snapshot 按 PageCanvas 合成；Gallery 主题色板可切换材质并显示实际生效状态。

- 新增 [WinUI Gallery](examples/gallery) 八页交互示例，包含窄窗导航、主题切换、代码复制、城市单元格编辑以及独立模块消费测试。
- 输入框支持只读、多行、密码遮罩和 Esc 命令。补齐表单校验、数字步进、搜索下拉、确认框、日期时间选择与系统目录选择。修复多行输入框快照右边缘的黑条。
- 表格新增按主键多选、TSV 复制、列设置保存与恢复、冻结列、水平滚动、拖动换列和自绘单元格。新增 TableView 筛选排序和分页索引、PageLoader 异步请求管理。
- Window.Activation 提供修饰键和双击信息。自绘控件按需实现 CopyView 处理 Ctrl+C。扩展了 Column、FileDialog 的字段，使用无字段名复合字面量的项目需改为按字段名初始化。

- 新增局部半透明绘制：`gfx.Raster.FillAlpha` / `RoundedAlpha`、`host.Frame.FillAlpha` 与 `widget.PanelAlpha`。圆角按互不重叠的角块与条带绘制，半透明内部无重叠暗缝，alpha 255 保持实色路径。新增 `host.Options.Opacity`、`Window.SetOpacity` / `Opacity` 整窗透明度（0/255 完全不透明，原生子窗随窗口半透明），离线工单示例增加半透明卡片与 100%/88% 切换。

- 修复单行输入框中文占位提示的字体回退。新增可选 `Edit.Submit` 回车命令，输入法确认候选词时不提交。工单备注和监控设置已接入。
- 文件选窗支持 `FileDialog.Filters` 多组文件类型和 `DefaultExt` 默认后缀。工单示例提供所有文件与文本脚本两组筛选。

- 发布准备包括公开 API 指南、可再生成的声明快照及离线候选包验证脚本。工单详情支持单行中文备注，按记录编号保存在窗口内存，关闭窗口即清除。

- 增加按权重布局、分割面板、可关闭标签和带溢出菜单的工具栏。长菜单可用键盘和滚轮翻阅。工单示例支持多页详情。

- 增加可见行表格、树、列宽拖动、选择框与进度条。新增离线工单示例和独立消费测试。
- 增加悬停提示、短消息、右键菜单、原生打开与保存选窗、异步 Unicode 剪贴板。补齐遮挡、超时、资源和窗口关闭回归。

- 新增 `widget` 包，提供按钮、标签、单行输入框、下拉菜单、纵向滚动条、面板和面积折线图。独立监控示例使用这些控件，工具栏可直接调整刷新间隔，进程列表支持拖动滚动条。
- 宿主支持客户区内浮层、键盘导航与捕获式拖动。菜单遮住输入框时保留原生窗口，只裁剪重叠区域。关闭菜单时恢复视口和触发按钮的焦点。

- 新增原生子窗口逐帧托管、视口裁剪、原生单行输入框、IME 组合处理、滚轮输入和所属窗口模态弹窗。输入框的首帧、裁剪、焦点、DPI 和 GDI / USER 回收测试已纳入门禁。
- 独立资源监控新增可过滤、排序和翻页的进程页，支持按窗口设置名称和刷新间隔。

- 新增多窗口运行时，支持无边框拖动、缩放、最大化、按窗口切换主题和 DPI、键盘与鼠标命中、后台任务投递和离屏快照。
- 增加独立资源监控示例，展示 CPU、内存、系统盘与网络的实时曲线。外部模块验证、双窗口 DPI 重排、句柄回收与采样差值测试已纳入双架构脚本。

- 增加 host 测试入口，隔离桌面并收回遗留子进程。原生剪贴板检查使用非交互窗口站。增加桌面校验、退出码、超时及控制进程中断回归。

- 建立独立 Go 模块，支持通过本地路径引入。暂未承诺稳定 API。
- 公开 gfx 的几何、颜色、主题、离屏 Surface 和 Raster 绘图能力，保留 Win32 系统调用为模块内部实现。
- 提供 hello 浅深色 PNG 示例和独立的双架构门禁，覆盖外部 Go 项目、源码边界和双窗口资源回收。
- 增加每窗口字体集、14 个文字角色、中文回退、分段测量、末尾省略和折行。支持在绘制消息以外测量。
- 增加图标坐标转换、8 个线形图标和有容量上限的图标缓存。
- 统一亮暗主题、3 组强调色及面板色阶。已有 DefaultTheme 接口继续使用靛紫主色。
- hello 示例增加中文标题与图标。双窗口门禁覆盖字体、图标、DC 选入恢复及资源释放。
- 无障碍新增可选扩展 `host.AccessibilityTreeView`（`AccessibilityTree`）与表格 `widget.Table.AccessibilityTreeNodes`（`TableAccessibilityLabels`）：在显式启用窗口的 UIA 根上提供只读 Fragment/FragmentRoot 子树、父子/兄弟导航、稳定 RuntimeId、裁剪后屏幕物理边界、按点与焦点查询及只读 `Grid`/`GridItem` 语义（支持百万行逻辑行数而只物化可见区，不调用 `CellText`，不暴露业务正文/编辑值，原生 Edit 由系统直接暴露不重复代理）；未实现扩展或 `Enabled=false` 时保持旧根行为与零树构建。不支持的模式与 `SetFocus` 明确返回不支持，外部引用失效后安全返回元素不可用。旧 `AccessibilityView`、`AccessibilityContent`、`Window` 等导出结构体与字面量保持不变。
- 键盘与焦点新增 `Window.MoveFocus` 线性与四向空间导航（跳过禁用、移除、停放与离屏目标，`KeyView`/`KeyDownView` 未消费方向键时后备触发且不绕回）、`ShortcutTable`/`ShortcutCombo`/`ShortcutBinding`/`ShortcutConflictError` 作用域快捷键规范化冲突拒绝与单命令分派（一次非重复按键只触发一条命令，跨作用域与跨窗口独立）；Esc 保持 IME 组合→浮层/视图→模态优先级。
- 新增可选高对比度 `Window.EnableHighContrast`/`DisableHighContrast`/`SetHighContrastQueryFunc`/`RefreshHighContrast`/`HighContrastStatus`、`gfx.HighContrastTheme`/`HighContrastPalette`/`ContrastRatio`、`widget.HighContrastFocusFrame` 非颜色几何焦点/选中/错误提示，以及会话锁与 RDP 断连 `Window.HandleSessionEvent`/`SessionSuspended` 预编辑冻结与还焦（仅窗口已活动时恢复，不抢前台）。默认高对比度跟踪关闭，默认浅/深主题不变；只读系统查询不修改系统设置。更新 `examples/accessibility`（保留 P20 平面快照并展示子树、表格、原生 Edit、冲突反馈和高对比度切换）与无障碍支持矩阵/手工复核文档。
