# 中文输入、候选区域与只读无障碍

宿主提供进程内只读语义快照、可选的 UI Automation 窗口根提供程序和输入法候选区域查询。
在 P20A 只读根之上，视图可额外实现可选扩展接口 `host.AccessibilityTreeView`（`AccessibilityTree() host.AccessibilityTreeContent`）显式开启**只读自绘控件子树**（Fragment/FragmentRoot 导航、裁剪后屏幕物理矩形、稳定 RuntimeId、Grid/GridItem 表格只读语义），以及作用域快捷键、方向键空间导航、会话锁/RDP 断连冻结恢复和可选系统高对比度主题映射。原生 EDIT 继续由系统直接暴露，不重复代理。未声明的能力（Invoke/Value 等执行模式、UIA 事件广播）明确返回不支持。手工复核与未实测清单见第 7、8、9 节。

## 1. 接入示例与快速验证

### 1.1 可选接口启用

现有 `host.View` 接口与 `host.Options` 零值完全不变。`View` 只需额外实现 `host.AccessibilityView` 即显式开启该窗口的只读语义与 UIA 根响应：

```go
type myView struct {
    rButton gfx.Rect
}

func (v *myView) Draw(f *host.Frame) {
    v.rButton = gfx.Rect{Left: f.Px(20), Top: f.Px(50), Right: f.Px(180), Bottom: f.Px(82)}
    f.Hit(idButton, cmdButton, v.rButton)
    f.Text(v.rButton, gfx.FontBody, f.Theme.Text, "保存", gfx.AlignCenter)
}

func (v *myView) AccessibilityContent() host.AccessibilityContent {
    // Rect 使用当前帧客户区物理像素（已经由 f.Px 缩放一次），Name 必须是显式标签。
    return host.AccessibilityContent{
        WindowName: "订单详情",
        Enabled:    true,
        Nodes: []host.AccessibilityNode{
            {ID: idButton, Role: host.AccessibilityRoleButton, Name: "保存订单", Enabled: true, Rect: v.rButton},
        },
    }
}

func (v *myView) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) { /* 原有命令处理 */ }
```

未实现 `AccessibilityView` 的窗口：
- `w.a11y` 恒为 `nil`；`w.AccessibilitySnapshot()` 返回 `ok=false`；
- 每帧 `finishAccessibilityFrame` 提前返回，`testing.AllocsPerRun` 实测语义钩子 **0 次分配**；
- 收到 `WM_GETOBJECT`（包括 `lParam = -25` 与 `OBJID_CLIENT = -4`）一律走 `win32.Default`（系统默认处理），不创建任何 provider。

完整示例见 [`examples/accessibility/main_windows.go`](../examples/accessibility/main_windows.go)，仅使用公开 API（`gfx` / `host` / `widget`），原生 EDIT 不重复发布语义。

### 1.2 读取进程内快照与本地验证

```go
if snap, ok := w.AccessibilitySnapshot(); ok {
    // snap.WindowName, snap.Enabled, snap.Focused, snap.Nodes（新切片值拷贝）
    // 每个 node 含 ID / Role / Name / Enabled / Focused / ScreenRect（裁剪后屏幕物理像素）
}
```

- 在隔离桌面跑示例冒烟（不会在前台弹窗）：

  ```powershell
  $env:CGO_ENABLED = '0'; $env:GOWORK = 'off'
  Push-Location framework\winui
  go run .\examples\accessibility -smoke
  Pop-Location
  ```

  示例 `-smoke` 内部自行调用 `host.RunChecks(30*time.Second, ...)` 进入私有桌面验证后退出，不在前台显示窗口（实测构建与 `-smoke` 退出码均为 `0`）。

- 示例测试入口 `examples/accessibility/main_windows_test.go` 的 `TestMain` 使用 `host.RunChecks(0, m.Run)`。
- `examples/accessibility` 的 `package main`（含 `_test.go`）不导入 `internal/win32`、`uitest` 或 `golang.org/x/sys/windows`；客户端侧系统调用仅用标准库 `syscall`/`unsafe`。

---

## 2. 生命周期、并发与销毁语义

### 2.1 进程内快照生命周期

`host/app_windows.go` 仅增加私有字段 `a11y *a11yWindowState` 和 4 处最小挂钩（未改窗口位置、呈现与回收计时器）：

| 时机 | 挂钩 | 行为 |
| --- | --- | --- |
| `wmPaint` 中 `w.draw(...)` 返回后 | `w.finishAccessibilityFrame(hwnd)` | UI 线程当帧提取显式 `AccessibilityContent()`、焦点 ID、裁剪区、overlay 矩形、原生挂载子控件 ID，构建全新不可变 `AccessibilitySnapshot` 并原子发布；若已有 provider 同步 `StoreRoot` |
| `wmShowWindow` 隐藏或最小化 | `w.invalidateAccessibility()` | 立即 `snapshot.Store(nil)` 并使 provider 失效，路由计数回减 |
| 帧完成时发现不可见/最小化或类型未实现 | `finishAccessibilityFrame` 内检查 | 未实现视图若曾有 `a11y` 则清理；不可见则失效 |
| `detach()`（销毁） | `w.destroyAccessibility()` | **先原子失效**（快照置 nil、provider `state.Store(nil)`），再释放窗口自身持有的 1 次 COM 引用并清空 `w.a11y` |

快照保证：
- **不保留 `Frame`、不借用 `Nodes` 切片、不存闭包**；每次读取 `AccessibilitySnapshot()` 返回 `Nodes` 切片值拷贝；即使视图复用底层数组（示例中的 `nodeScratch`）也安全。
- 名称只来自显式 `WindowName`（为空时回退显式 `Options.Title` 窗口标题）与显式节点 `Name`；**绝不**从 `Edit.Value`、密码框、IME 预编辑串、剪贴板、文件路径或业务字段自动提取。
- 原生挂载子 HWND（如 `Frame.Edit` 创建的 EDIT）的 `WidgetID` 从自绘语义列表排除，避免与系统对原生 EDIT 的可访问性重复发布；ID 为 `0` 跳过；重复 `WidgetID` 取首次出现项；同 `WidgetID` 在不同窗口各自独立保存互不污染。
- `Focused` 来自当帧 `w.input.focus.id`（自绘节点）与 `win32.Focus()`（根窗口），overlay 打开或模态打开时不保留陈旧聚焦标志。
- 几何裁剪：`Rect ∩ frame.ClipBounds() ∩ win32.Client(hwnd)`，非空再与 overlay 相交检查（被当前浮层遮挡的节点暂不列入），最后加 `ClientToScreen(hwnd, (0,0))` 屏幕原点（**纯平移，不二次乘 DPI**）。窗口移动与 96/144/192 DPI 切换后由当帧几何自动更新。
- 模态与禁用：`Enabled = content.Enabled && win32.Enabled(hwnd) && w.dialog == nil`；被模态禁用期间根 `Enabled` 与 provider `IsEnabled` 均为 `false`，模态关闭后恢复。

### 2.2 UIA Provider 并发模型与销毁后外部引用

底层实现位于 `internal/win32/accessibility_windows.go`（`SimpleProvider`）：

- **ABI 与布局**：7 槽 vtable（`QueryInterface`/`AddRef`/`Release`/`get_ProviderOptions`/`GetPatternProvider`/`GetPropertyValue`/`get_HostRawElementProvider`），IID `D6DD68D1-86FD-4332-8666-9ABEDEA2D24C`。`UIAVariant` 采用 `VT uint16 + Reserved [3]uint16 + Val [2]uintptr`，在 amd64 为 24 字节、386 为 16 字节，与 Windows `VARIANT` 布局一致。HRESULT 全部写十进制有符号 `int32` 常量（源码门禁要求），通过变量转 `uint32`/`uintptr` 返回。
- **无锁读快照**：`SimpleProvider` 用 `atomic.Pointer[providerState]` 指向不可变 `providerState`（只含 `hwnd/name/enabled/focused/focusable` 值拷贝）。COM 回调在任意线程直接 `Load()` 读取，**不加锁、不访问 `Window`/UI 对象、不同步 `SendMessage`/`Post` 等待 UI 线程**。
- **内存钉住**：`runtime.Pinner` 钉住 `SimpleProvider`（含内嵌 COM 对象头），并在持有 COM 引用期间保留 Go 强引用，最后一次 `Release` 归零时解除钉住并移除强引用。外部线程在窗口销毁后只要仍持有有效引用，调用不会访问已释放内存。
- **失效语义**：`Invalidate()` 是原子写，无系统调用、无锁；此后 `GetPropertyValue`、`GetPatternProvider`、`get_HostRawElementProvider` 均返回 `UIA_E_ELEMENTNOTAVAILABLE (-2147220991, 0x80040201)` 并输出 `VT_EMPTY`/NULL。窗口关闭后残留外部引用查询安全返回元素失效，最后由外部调用方 `Release()` 释放至引用计数 0 并解除钉住。
- **`WM_GETOBJECT` 路由与 Win7 能力探测**：
  - 仅当 `int32(lParam) == -25`（`UiaRootObjectId`；兼容符号扩展 `-25` 与零扩展 `0xFFFFFFE7`）且窗口显式实现 `AccessibilityView`、窗口可见、系统导出函数存在时处理。
  - `OBJID_CLIENT (-4)`、`OBJID_WINDOW (-1)` 等其他 ID 或非法值一律回退系统默认处理。
  - 能力探测全部使用 `windows.NewLazySystemDLL` + `proc.Find() == nil` 守卫：`UIAutomationCore.dll!UiaReturnRawElementProvider`、`UiaHostProviderFromHwnd` 及 `oleaut32.dll!SysAllocStringLen` 任一缺失即视为不支持并回退默认窗口过程（满足 Win7 降级保护要求）。BSTR 用 `SysAllocStringLen` 分配、客户端用 `VariantClear` 或 `SysFreeString` 释放；标量布尔返回 `VT_BOOL`（`VARIANT_TRUE = -1`）、控件类型返回 `VT_I4 = 50032`（`UIA_WindowControlTypeId`）。
- **关于 `UiaDisconnectProvider` 的实测结论（重要）**：本实现**不在销毁时调用 `UiaDisconnectProvider`**。实测对经 `WM_GETOBJECT` + `UiaReturnRawElementProvider` 返回的 provider 调用 `UiaDisconnectProvider` 返回 `0x80070057 (E_INVALIDARG)`——该 API 面向事件通知 provider 而非 `WM_GETOBJECT` 根 provider。正常生命周期由 UIA 代理与客户端各自释放其引用：真实系统客户端 `CUIAutomation::ElementFromHandle` 消费 token、释放 `IUIAutomationElement` 后，provider 在窗口销毁时即刻回到基线计数（`LiveSimpleProviderCount` 归零）。测试中的纯引用计数/竞态用例直接拿缓存 `ensureA11yRootProvider()` 测 COM 引用，避免手工 `SendMessage(WM_GETOBJECT)` 产生无人消费的 token。

---

## 3. 支持表（能力边界）

下表分两层说明：前 9 行为 P20A 既有根能力（保持不变），其后为 P36 新增能力与限制。所有自动化测试均在包级隔离桌面（`host.RunChecks`）运行，真实客户端用例使用独立 COM MTA 线程驱动系统 `CUIAutomation`，通过 UI 消息泵限时等待结果。

| 能力项 | 状态 | 说明与验证方式 |
| --- | --- | --- |
| 默认关闭、不改变现有 `View`/`Options` | ✅ 已交付并测试 | 未实现 `AccessibilityView` 的窗口：0 语义状态、0 每帧语义分配、`WM_GETOBJECT` 走系统默认。仅实现旧 `AccessibilityView`（未实现 `AccessibilityTreeView`）的窗口仍走原 7 槽 Simple 根与平面快照行为，不创建树 |
| 进程内只读快照 `Window.AccessibilitySnapshot()` | ✅ 已交付并测试 | 窗口名、根启用/聚焦、节点稳定 `WidgetID`、粗粒度 `Role`、显式 `Name`、`Enabled`/`Focused`、裁剪后屏幕物理像素 `ScreenRect`（`Nodes` 保持视图 `AccessibilityContent.Nodes` 语义） |
| 同 ID 跨窗、重复 ID、零 ID、原生 EDIT ID 过滤 | ✅ 已交付并测试 | 重复 ID 先者胜；原生挂载子控件不重复发布（自定义树同样强制过滤原生 `WidgetID`，即便调用方误把 Edit ID 放进 `Nodes`） |
| 浮层遮挡、模态禁用、DPI/移动、隐藏/显示/销毁 | ✅ 已交付并测试 | 树节点判定：中心点落入浮层矩形的自绘节点视为遮挡剔除（容器中心未被遮挡时保留容器和其余子节点）；窗口隐藏/销毁时子树立即原子失效；恢复后重新按当帧几何发布 |
| 只读 UIA 根节点 (`IRawElementProviderSimple`) | ✅ 已交付并经真实客户端验证 | 7 槽 Simple 接口、ProviderOptions=2（`ServerSideProvider`）、`get_HostRawElementProvider` 宿主提供程序 |
| 根节点 UIA 属性 | ✅ 已交付 | `Name(30005)`、`ControlType(30003, 50032 Window)`、`IsEnabled(30010)`、`HasKeyboardFocus(30008)`、`IsKeyboardFocusable(30009)`；未支持属性返回 `S_OK + VT_EMPTY` |
| 未知 IID / 空输出指针 / 缺失系统导出函数 / 未启用 HWND 回退 | ✅ 已交付并测试 | 未知 IID 返回 `E_NOINTERFACE (0x80004002)` 且 `*out=0`；空 `out`/`riid` 返回 `E_POINTER`；`Uia*`/`SysAllocStringLen` 等导出用 `Find()` 探测，缺失安全降级；`NewLazySystemDLL` 无硬链接 Win8+ 专属入口 |
| 外部 COM 引用在窗口销毁后的安全行为 | ✅ 已交付并测试 | `Invalidate` 后迟到/并发调用安全返回 `UIA_E_ELEMENTNOTAVAILABLE (0x80040201)`（导航找不到子项等个别查询按契约返回 `S_OK+NULL`），不访问 HWND 或 `Frame`、不阻塞 UI 线程；外部引用最终释放后存活 provider/proxy 计数回基线 |
| 自绘子树 Fragment / FragmentRoot 导航（`IRawElementProviderFragment` 9 槽、`IRawElementProviderFragmentRoot` 5 槽，均直接继承 `IUnknown`） | ✅ 已交付并经真实客户端验证 | 根与每个物化子节点提供独立接口指针（同一 COM 对象跨接口 QI 身份一致、引用计数共享）；支持 `Navigate`（Parent/Next/Prev/FirstChild/LastChild）、`GetRuntimeId`（HWND 根返回 `S_OK + NULL` 由系统提供身份，子节点返回 `VT_I4` SAFEARRAY，首元素 `UiaAppendRuntimeId=3`）、`get_BoundingRectangle`（`UiaRect`：left/top/width/height 4 个 `double`，裁剪后屏幕物理像素）、`GetEmbeddedFragmentRoots`（空 SAFEARRAY）；子节点 QI `FragmentRoot` 返回 `E_NOINTERFACE` |
| `IRawElementProviderFragmentRoot` 按点命中与焦点查询 | ✅ 已交付并测试 | `ElementProviderFromPoint(x, y float64)` 保留双精度与负坐标小数不截断（amd64 通过 41 字节只读 RX 服务端跳板转发双精度浮点参数、386 直接重建 float64，避免 `NewCallback` 不支持 float64 参数的限制）；点在根外返回 `S_OK+NULL`；`GetFocus` 返回当前聚焦 Fragment（无聚焦返回 `S_OK+NULL`） |
| 子树节点属性与系统客户端遍历 / `FindAll` | ✅ 已交付并经真实客户端验证 | 支持 `Name`、`ControlType`（Button/Group/StatusBar/Table/DataItem/Header/HeaderItem/Text/CheckBox/RadioButton/TabItem/ListItem/Custom）、`IsEnabled`、`HasKeyboardFocus`、`IsKeyboardFocusable`、`IsOffscreen(30022)`、`PositionInSet(30152)`、`SizeOfSet(30153)`；真实 `IUIAutomationTreeWalker`（Raw/Control 视图）与 `FindAll` 枚举均只出现一次自定义标签，零业务正文泄露 |
| 表格只读 `IGridProvider` / `IGridItemProvider` 与对应 Grid/GridItem 属性 | ✅ 已交付并经真实客户端验证 | 见下方 3.1 节专门契约与限制 |
| 可执行 Pattern（`Invoke`、`Value`、`Toggle`、`SelectionItem` 等）与 `SetFocus` | ❌ 不支持（只读边界，设计排除） | `GetPatternProvider` 对未实现/不支持模式（含 Invoke）返回 `S_OK + NULL`（`patternId <= 0` 返回 `E_INVALIDARG`）；`Fragment.SetFocus` 明确返回 `E_NOTIMPL (-2147467263)`。测试通过 `HasKeyboardFocus` 属性与 `GetFocus` 验证焦点变化，不宣称 `SetFocus` 可写 |
| UIA 属性变更/焦点/结构事件、`UIAAutomation` 事件通知 | ❌ 未交付 | 只读快照同步不广播 UIA 事件；屏幕阅读器对即时重读的适配需实机复核 |
| `IUIAutomation::GetFocusedElement` 在隔离桌面上的表现 | ⚠️ 环境限制已记录 | 非输入隔离桌面没有系统级前台窗口归属，`GetFocusedElement` 实测返回桌面根（名称 `"桌面 1"`）；节点焦点状态本身已通过客户端 `HasKeyboardFocus` 属性移动与 `FragmentRoot.GetFocus` 正确验证。实机交互会话需按第 8.2 节手工复核 |
| 屏幕阅读器（NVDA、讲述人等）端到端朗读可用性 | ⚠️ **未声明端到端支持** | 已验证系统 UIA 客户端树遍历/属性/Grid 读取与原生 EDIT 不重复；尚未在真实交互前台用 NVDA/讲述人做完整朗读验收（见第 8.1 节手工步骤） |

### 3.1 P36 自绘子树接入与表格 Grid/GridItem 契约

#### 接入示例（可选扩展，不改变旧接口）

视图在实现 `host.AccessibilityView` 的基础上再实现 `host.AccessibilityTreeView`。只有 `AccessibilityTree().Enabled` 为 `true` 且已发布当帧节点时才构建/发布子树；`Enabled=false` 或未实现该接口时不做树输入转换、走原有根逻辑：

```go
type myTreeView struct {
    // 原有 View / AccessibilityView 字段...
    rSave, rTable gfx.Rect
    table         widget.Table
    treeNodes     []host.AccessibilityTreeNode // 每帧在 Draw 末尾重建/复用的切片
}

func (v *myTreeView) AccessibilityTree() host.AccessibilityTreeContent {
    return host.AccessibilityTreeContent{
        Enabled: true,
        Nodes:   v.treeNodes, // host 当帧立即拷贝必要字段，不借用底层切片跨帧使用
    }
}

// 在 Draw 末尾（Table.Draw 之后）生成表格节点，再拼入其它自绘控件节点：
labels := widget.TableAccessibilityLabels{
    RowName:  func(viewRow int, rowKey uint64) string { return fmt.Sprintf("第 %d 行", viewRow+1) },
    CellName: func(viewRow, colPos int, rowKey, colKey uint64) string { return fmt.Sprintf("第%d行第%d列", viewRow+1, colPos+1) },
}
v.treeNodes = append(v.treeNodes[:0], headerAndButtonNodes...)
v.treeNodes = append(v.treeNodes, v.table.AccessibilityTreeNodes(idTable, 0, "订单列表", true, v.cols, v.totalRows, labels)...)
```

注意：
- `AccessibilityTreeNode.Rect` 为当帧客户区物理像素（已用 `f.Px` 换算一次），`buildTreeInputs` 负责与客户区/裁剪区求交并加屏幕原点，**不得**预先乘 DPI 或预加屏幕坐标。
- 子节点 `ParentID=0` 挂在 UIA 根下；父节点被裁剪或遮挡剔除时，存活的后代重挂到最近的存活祖先，避免出现悬空父指针。
- 名称 `Name` 只能传**显式提供的安全标签**；宿主绝不自动读取 `Edit.Value`、密码、预编辑串、剪贴板、路径或 `CellText` 业务正文。

#### 表格 Grid / GridItem 精确语义

通过 `widget.Table.AccessibilityTreeNodes(tableID, parentID, name, enabled, cols, total, labels)` 生成表根（`Role=table`、`UIA_TableControlTypeId=50036`、`IGridProvider`）、表头容器 + 表头项（`HeaderItem`）、可见行（`DataItem`）与单元格（`DataItem`、`IGridItemProvider`）：

| 项目 | 取值与行为 |
| --- | --- |
| `Grid.RowCount`（`GetCurrentRowCount`、属性 `30062`） | `total`（逻辑总行数，可为 1,000,000） |
| `Grid.ColumnCount`（`get_ColumnCount`、属性 `30063`） | `cols` 中**非隐藏列**数量（隐藏列不计入） |
| `GridItem.Row`（属性 `30064`） | 当前排序/筛选视图中的**绝对 0 基行号**（与滚动偏移无关，直接取 `Table` 已物化可见行的视图索引） |
| `GridItem.Column`（属性 `30065`） | 当前**非隐藏列**序列中的 **0 基列序**（列隐藏、重排后同步更新） |
| `RowSpan` / `ColumnSpan`（`30066`/`30067`） | 恒为 `1` / `1`（不支持跨行跨列合并） |
| `GridItem.ContainingGrid` | 所属表格的 `IRawElementProviderSimple*` / 客户端 `IUIAutomationElement`；`CompareElements` 与 `CompareRuntimeIds` 与表根一致 |
| `IGridProvider.GetItem(row, col)` | `row<0`、`col<0`、`row>=RowCount` 或 `col>=ColumnCount` 返回 `E_INVALIDARG`；合法但在当前视口**未物化**的行列返回 `S_OK + NULL`（不伪造完整虚拟化物化、不临时扫描数据源补建行）；当前视口已物化的 cell 返回其 `IRawElementProviderSimple*` |
| `GetItem` 的 `col` 入参约定 | 与 `ColumnCount` 和 `GridItem.Column` 一致，使用当前非隐藏列序的 0 基序号（`col=0` 表示当前第一可见列） |
| 数据源读取与节点规模 | `AccessibilityTreeNodes` 只读 `Table.Draw` 已收集的当前可见行/列与行键：**0 次 `CellText` 调用、0 次 `RowKey` 调用**。节点数与读取量只随固定视口（可见行列数）增长，与 `total` 是 1,000 还是 1,000,000 无关；自动化测试已实测 1,000 与 1,000,000 行下 `B/op`、`allocs/op` 完全一致 |
| 名称隐私 | 表头 `Name` 默认取 `Column.Label`（可用 `HeaderName` 覆盖）；行与 cell `Name` 默认是 `"行 N"` / `"单元格 行N 列M"` 纯索引标签，或调用方显式 `RowName`/`CellName` 返回值；**绝不调用 `CellText`**，绝不暴露业务正文哨兵文本 |
| 表节点 ID 稳定性 | 表头/行/cell 节点 `ID` 由 `tableID` 与稳定行键 `RowKey` / 列 `Key` 派生；排序交换行顺序后同一稳定行键的行/cell RuntimeId 不变，而 `GridItem.Row` 更新为新绝对行号（已实测 `GetRuntimeId` SAFEARRAY 跨排序保持相等） |
| 原生 Edit 共存 | 原生 `host.Edit` 子 HWND 不进入自定义 Fragment 子树（`buildTreeInputs` 按当帧原生 `WidgetID` 集合过滤），系统 UIA  walker 在窗口根下仍能枚举到系统原生 EDIT 提供程序；两者互不重复、互不伪造 |

**其它表格限制**：
- `Table` 滚动、隐藏列、重排、排序/筛选依赖 `Table.Draw` 刷新当前帧的可见行缓存后再生成 `AccessibilityTreeNodes`（调用顺序必须在当帧 `Table.Draw` 之后）。若业务直接修改了筛选条件但尚未重绘，子树仍对应上一帧已绘制视口。
- 表头节点归入 `Header` 容器下（`ParentID` 为表根），数据行 `Row` 也直接挂在表根下；真实 `IUIAutomationTreeWalker` 在表根子树内可同时遍历到表头分支与行分支。不支持自定义非矩形表头跨列合并语义。
- 当调用方传入 `TableAccessibilityLabels{}`（nil 回调）时，全部回退到纯索引名称：行标签 `"行 N"` 使用绝对视图行号 `N=vr.index+1`（滚动后仍不重复），单元格标签 `"单元格 行N 列M"` 使用绝对行号与当前非隐藏列序。

---

## 4. IME 候选位置计算与查询

### 4.1 `ComputeIMECandidatePlacement`

纯函数、无 Win32/IMM 调用、无 DPI 缩放、不移动真实输入法窗口、不向其他进程模拟按键。

输入 `IMECandidateGeometryInput`（全部 `int64`）：
- `Caret`：当前 DPI 下 **EDIT 客户区物理像素**插入符矩形（`Top < Bottom` 必须为正高度；允许 `Left == Right` 的零宽插入符竖线）。
- `Clip`：EDIT 可见客户区有效裁剪矩形（同为客户区物理像素）。
- `ScreenOrigin`：EDIT 客户区 `(0,0)` 对应的屏幕物理像素原点。
- `WorkArea`：显示器工作区 `rcWork`（屏幕物理像素）。
- `CandidateWidth` / `CandidateHeight`：候选窗尺寸（物理像素）；`<= 0` 时使用默认 200×160 物理像素。

规则：
1. `WorkArea` 为空或 `Clip` 为空，或 `Caret` 高度非正/左右颠倒 -> `Available = false`。
2. `Caret` 平移到屏幕坐标后与 `Clip`（屏幕系）或 `WorkArea` 不相交（插入符已离屏/被裁掉）-> `Available = false`。
3. 优先放插入符下方（`Y = sCaret.Bottom`，`Kind = IMECandidateBelow`）；下方剩余空间 `< CandidateHeight` 时换到上方（`Y = sCaret.Top - CandidateHeight`，`Kind = IMECandidateAbove`）；随后将 X/Y 钳位进 `[WorkArea.Left, WorkArea.Right - W]` 与 `[WorkArea.Top, WorkArea.Bottom - H]`（工作区比候选窗还窄时贴工作区左上边界）。
4. 所有计算在 `int64` 域进行，覆盖负坐标多显示器、超 `int32` 坐标精度边界、横向滚动位移（随插入符客户区 X 平移线性移动）、DPI 变化（调用方给新物理像素，函数内不二次缩放）、部分遮挡与滚动离屏。

### 4.2 查询正在组合的输入框

在窗口所属 UI 线程调用 `w.IMECandidateBounds(width, height)`。输入尺寸和返回的屏幕坐标均为物理像素。查询使用 `GetGUIThreadInfo` 核对插入符所属窗口，使用 `ClientToScreen` 转换原点，再按输入框裁剪范围和显示器工作区计算可用位置。调用方不得再次缩放。

```go
if p := w.IMECandidateBounds(260, 96); p.Available {
    // 将 p.X、p.Y 传给应用自己的辅助提示层。
}
```

只有当前窗口内处于组合态且获得焦点的可见 `host.Edit` 提供位置。密码框、停放的输入框、裁剪区外或被提示遮挡的插入符、模态阻挡、跨线程、关窗和系统查询失败时均返回不可用。原生输入法仍管理自己的候选窗，宿主不调用 `ImmSetCandidateWindow` 或 `ImmSetCompositionWindow`，也不补发字符。

## 5. 输入矩阵：新增用例相对 P11 / P16 的增量边界

所有测试在包级隔离桌面执行（`host` 的 `TestMain` 走 `host.RunChecks`），不操作真实剪贴板、不结束真实进程、不改真实注册表。

| 新增测试函数 | 相对 P11 / P16 多覆盖的边界 |
| --- | --- |
| `TestP20DualWindowIMEAndCrossRouting` | P11 `TestEditIMECompositionLifecycle` 只覆盖单窗口组合生命周期；本用例在 96 DPI 与 192 DPI **两个独立 HWND** 中放置**相同 `WidgetID`** 的 EDIT：验证组合开始→预编辑→`GCS_COMPSTR`/`GCS_RESULTSTR` 结果更新→结束→随后 `WM_CHAR` 全链路模型文本与提交次数；组合中 Enter（含 `WM_CHAR` 13）/Tab/首次 Esc 交给输入法（模型不被预编辑污染、不触发 Submit/Cancel、首次 Esc 还原原生预编辑到 `s.last`）；非组合态单独结果（standalone `GCS_RESULTSTR`）不错误锁存 `composing`；跨窗口直接对未聚焦 w1 子 HWND 注入 START/Esc 只影响 w1 槽位、绝不清除 w2 组合态；两窗口各自非组合 Enter 提交归属严格隔离。 |
| `TestP20TabShiftTabButtonAndOverlayRouting` | P11 `TestEditTabOrderHiddenRemoved` 与 `TestOverlayBlocksUnderlyingAndRestoresFocus` 未组合 `Edit.Submit/Cancel` 同时存在时的浮层命令拦截；本用例验证非组合 Tab/Shift+Tab（含 Shift+Tab 回绕与 96/192 DPI 顺序一致性）在 EDIT→自绘按钮→EDIT 间顺序切换；自绘按钮聚焦时 Enter 只触发按钮命令不触发 EDIT Submit；`Window.OpenOverlay` 打开后底层 EDIT 的 Enter 不提交、不误关浮层，浮层项 Enter/Esc 分别正确触发一次/零次命令并还原锚点聚焦；禁用按钮从命中与 Tab 序列移除且 Enter 无效；**组合中卸载 EDIT** 不泄露预编辑到模型也不触发残留命令。 |
| `TestP20ScrollParkReturnAndWindowReopen` | P16 `TestP16ParkedFocusedEdit` 只测单个聚焦 EDIT 驻留，未组合第二输入框 Tab 顺序与组合态开关窗；本用例验证：非聚焦滚出视口的兄弟 EDIT B 在 Tab 中被跳过，B 回到视口后重新进入 Tab 顺序；聚焦 EDIT A 在组合中滚出视口驻留（park）时保持聚焦与模型值、驻留期 Enter 不提交、返回视口后 `WM_IME_ENDCOMPOSITION` 正常提交一次；同一 `App` 消息泵内关闭 A 并在 `Done()` 后新开第三窗口 C，验证新窗输入/Enter 只命中 C 模型与 C 的 Submit 计数，不串到已关闭窗口或并存窗口。 |

关闭窗口前，宿主先禁止正在组合的编辑器发布预编辑文本，再销毁原生子窗。单元格编辑的提交与取消仍由调用方处理。相关回归覆盖组合中关窗、浮层下的 Tab、不同 DPI 双窗的焦点切换、隐藏和销毁。

## 6. 隔离与压测证据

- **双窗口不同 DPI / 浅深主题 / 96、144、192 DPI**：输入矩阵覆盖 96 与 192 DPI 双窗，语义几何测试覆盖 96/144/192 DPI 与屏幕移动位移，30 次开关循环在明暗交替主题下运行。
- **重入**：`Activate` 回调内部（真实鼠标点击触发自绘节点命令）重入请求根 provider，验证不会重入加锁死锁或重复分配。
- **跨线程读取与关闭竞态**：4 个外部 goroutine 用原始 COM vtable `GetPropertyValue` 并发读 `Name`（BSTR 解码 + `VariantClear`）、`IsEnabled`、`HasKeyboardFocus`，同时 UI 线程连续修改窗口根名称、重绘、交替 Hide/Show，最后在读者仍在高频读取时 `Close()` 目标窗口。实测单轮读取完成 **269,580** 次（amd64 压测波动约 26 万–32 万次）、异常 HRESULT **0**；结束后外部 `Release` 返回 0，`LiveSimpleProviderCount` / 语义窗口状态 / 路由计数全部精确回到测试前基线。另有 `internal/win32` 纯 provider 并发压测（约 14 万次可用读 + 11 万次失效后读、`bad=0`）。
- **预热后 30 次开关/切焦点**：先 5 轮预热使字体/GDI/主题缓存稳定，`uitest.StableHandleBaseline` 采样后 30 次循环（每轮两次真实鼠标点击切焦点、DPI 96↔144 切换、开 `WM_GETOBJECT` provider 持外部引用、关窗销毁后在 `Run` 返回后释放外部引用）：
  - 实测 GDI `2 -> 2`（delta=0）、USER `1 -> 1`（delta=0），均 ≤ 0 净增长；
  - 存活 provider、语义 window state、route 计数每轮都精确等于基线；
  - 额外验证 5 个窗口关闭后仍持有外部引用的 provider：计数保持 `base+5`，属性查询全部返回 `UIA_E_ELEMENTNOTAVAILABLE` 且 `VT_EMPTY`，外部释放后回到 `base`。
- **真实系统 UIA 客户端集成**：
  - 独立示例 HWND（`examples/accessibility`）：独立锁定 OS 线程（`LockOSThread`）`CoInitializeEx` + `CoCreateInstance(CLSID_CUIAutomation)`，`ElementFromHandle` 读取 `get_CurrentName` 与 `GetCurrentPropertyValue(Name)`，返回 `uiTID != clientTID`，各 HRESULT 均 `0x00000000`，名称均为 `"P20A 自绘无障碍示例窗口"`，`elemReleaseRefs=0 autoReleaseRefs=0`。
  - `host` 路由测试同样经真实 `CUIAutomation` 客户端验证 `dispatch -> WM_GETOBJECT -> UiaReturnRawElementProvider token` 完整链路，读回显式根名 `"显式根名称 A"`、`IsEnabled = VARIANT_TRUE`、`ControlType = 50032` 并完整释放 COM 引用。

---

## 6.5 键盘、快捷键、高对比度与会话恢复（P36）

### 6.5.1 焦点导航、激活与 Esc 优先级

- **Tab / Shift+Tab**：保持原顺序语义（沿当帧已登记的命中/可聚焦区域移动，跳过 `id==0` 项与未登记项），`Shift` 读取系统线程键态；原生 `Edit` 在非组合态收到 Tab 时更新 `input.focus` 并调用 `focusTarget`。
- **方向键后备空间导航**：主窗口 `WM_KEYDOWN` 收到 `← ↑ → ↓`（虚拟键码 `37/38/39/40`）时，先执行原优先级（`KeyDownView.KeyDown` → 原 `switch` 分支 `KeyView.Key`），仅当视图 `Key` 返回 `false`（未消费）时才调用 `w.MoveFocus(FocusLeft/Up/Right/Down)`。空间导航按主轴距离 + 2 倍交叉轴偏移评分，**到边界不绕回**；`MoveFocus(FocusNext/FocusPrevious)` 线性循环移动。
- **跳过失效目标**：禁用自绘按钮（视图当帧不为它调用 `f.Hit` 即自动从候选移除）、已移除控件、原生 `parked`/不可见 `Edit`、与当前 `win32.Client(hwnd)` 交集为空的离屏区域、浮层外控件均不成为 `MoveFocus` 候选。`MoveFocus` 从不调用 `View.Activate`。
- **Enter / Space 激活**：仅在非自动重复按键（`lp` 第 30 位 previous-state 位为 0）时激活当前聚焦 `target` 一次；重复消息不重复触发。当无聚焦控件时 Enter/Space 仍交给 `KeyView`。
- **Esc 优先级**：输入法组合中（任一子 `Edit` `composing`）优先转发给原生组合取消并返回（模型保持上次已提交值、不触发 `Edit.Cancel` 命令）→ 非组合态依次 `cancelPress` → `KeyView` → 若视图未消费且 `w.modal()` 则 `requestUserClose()`；浮层打开时按键走 `overlayKey`（`Esc`/`Tab` 关闭浮层并还焦给锚点 `w.overlay.anchor`）。

### 6.5.2 作用域快捷键与冲突检测

公开 API（均位于 `host` 包）：

- `ShortcutScope`：`ShortcutScopeWindow`（默认，空字符串等价）、`ShortcutScopeOverlay`、`ShortcutScopeModal`。
- `ShortcutCombo{Key uint32, Ctrl, Shift, Alt bool}`：`Key` 直接接收 Windows 虚拟键码，字母使用大写常量或显式调用 `host.ShortcutLetter('s')`。避免把小键盘和功能键误认作小写字母；`Valid()` 拒绝纯修饰键（`VK_SHIFT`/`VK_CONTROL`/`VK_MENU` 及左右变体）与 `Key==0`；`String()` 输出 `"Ctrl+Shift+S"` 等可读文本。
- `ShortcutTable`（零值可用）：`Register`、`Unregister`、`ClearScope`、`Lookup`、`Bindings`。`Window` 提供同名便捷方法 `RegisterShortcut`、`UnregisterShortcut`、`ClearShortcuts`。
- **冲突规则**：同一规范化 `scope` 与组合上，若已存在**不同** `Target` 或 `Command` 的绑定，`Register` 返回 `*ShortcutConflictError`（实现 `error`，支持 `errors.As`），错误消息含作用域、规范化组合字符串（如 `Ctrl+S`）、既有标签与新标签；**原绑定保持不变**。完全相同的 `Target+Command` 重复注册视为幂等更新（可改 `Label`）。不同 `Scope` 使用同一组合不冲突，同一组合在不同 `Window` 实例上各自独立存储（字段在未导出 `inputState` 中）。
- **单次触发与活动作用域**：非重复 `WM_KEYDOWN` 在进入 `KeyDownView`/`KeyView`/浮层处理前先查 `w.ActiveShortcutScope()`（浮层打开时为 Overlay，否则窗口；`DispatchShortcut` 只查当前活动作用域）。命中后只调用一次 `View.Activate(w, b.Target, b.Command)` 并 `return true`，**不会**再把同一非重复按键送进 `KeyView`。注册过的按键自动重复时直接消费，未命中仍按原 `KeyView` 契约继续分发。支持 `WM_SYSKEYDOWN` 的 Alt 组合。原生 EDIT 保留编辑、组合与剪贴板按键优先级。无 `Ctrl`/`Alt` 的非功能键不进入快捷键分发，保护普通字符输入。

### 6.5.3 可选高对比度检测与语义主题映射

- 默认窗口**不跟踪**系统高对比度：`w.input.hc.track` 为 `false` 时 `WM_SETTINGCHANGE(0x1A)`/`WM_SYSCOLORCHANGE(0x15)`/`WM_THEMECHANGED(0x31A)` 不触发任何查询，主题完全保持 `gfx.DefaultTheme(false/true)` 默认行为。
- `w.EnableHighContrast(fallback gfx.Theme)`：开启跟踪并以 `fallback` 为关闭/失败时的回退主题，立即执行一次 `RefreshHighContrast()`。默认查询函数只读调用 `SystemParametersInfoW(SPI_GETHIGHCONTRAST)` 与 `GetSysColor`（`Window`、`WindowText`、`Highlight`、`HighlightText`、`ButtonFace`、`ButtonText`、`GrayText`），BGR `COLORREF` 转换为 `0x00RRGGBB`，绝不写系统参数。
- `w.SetHighContrastQueryFunc(fn)`：注入自定义查询 `func() (gfx.HighContrastPalette, enabled bool, ok bool)`；传 `nil` 恢复只读系统查询。若正在跟踪会立即刷新一次。
- 刷新与回退规则（`RefreshHighContrast()` / `w.HighContrastStatus()` 返回 `HighContrastStatus{Tracking, Enabled, QueryFailed}`）：
  - `ok=false`（查询失败）：`Enabled=false, QueryFailed=true`，恢复 `fallback` 主题；
  - `ok=true, enabled=false`（系统 HC 关闭）：`Enabled=false, QueryFailed=false`，恢复 `fallback` 主题；
  - `ok=true, enabled=true`：应用 `gfx.HighContrastTheme(fallback, palette)`（语义色全部映射到系统调色板：`PageCanvas=Canvas`、`Text=Text`、`CardSurface=Panel`、`Accent` 默认取 `Highlight`、`Danger` 默认取 `Text` 或显式 `palette.Danger`）。
- `w.DisableHighContrast()`：关闭跟踪并恢复 `fallback` 主题；此后系统消息不再触发查询。
- `gfx.ContrastRatio(a, b gfx.Color) float64`：纯函数 WCAG 2.x 相对亮度对比度（黑白比约 `21:1`，同色比 `1:1`，参数顺序无关）。测试验证映射后文本/底色对比度 ≥ 7.0、焦点 Accent 对比度 ≥ 4.5。
- **非颜色几何提示** `widget.HighContrastFocusFrame(f *host.Frame, r gfx.Rect, focused, selected, hasError bool)`：不绘制任何文本，仅用几何厚度/位置区分状态——默认 `1px` 边框（`Border`）；聚焦为 `max(2, px(2))` 粗框 + 内部角标短线（`Accent`）；选中（非聚焦）为 `1px` 框 + 左侧 `max(3, px(4))` 厚引导条（`Accent`）；错误为 `max(2, px(2))` 粗框（`Danger`）+ 左上内方形角标。隔离测试已在 `96/144/192` DPI 对实际 `w.Snapshot()` 像素验证聚焦框厚度为 `2/3/4` 物理像素。

### 6.5.4 会话锁与 RDP 断连冻结恢复（不操作真实会话）

- 窗口过程处理 `WM_WTSSESSION_CHANGE (0x2B1)`：`wParam` 为 `7 (WTS_SESSION_LOCK)` 或 `4 (WTS_REMOTE_DISCONNECT)` 进入冻结；`8 (WTS_SESSION_UNLOCK)` 或 `3 (WTS_REMOTE_CONNECT)` 解除冻结。业务/测试也可在 UI 线程直接调用 `w.HandleSessionEvent(host.SessionEventLock)` 等枚举值或查询 `w.SessionSuspended()`。
- **冻结时**：记录当前 `input.focus` 到 `sessionSavedFocus`（若有），置 `sessionSuspended=true`，`cancelPress()` 取消按压/捕获，遍历子 `Edit` 槽位：对正在组合的槽位清除 `composing` 并在**非只读**且原生文本不同于上次已提交文本时恢复为 `s.last`（不写模型、不提交预编辑串、不调用 `Edit.Cancel`；只读槽位不执行 `SetText`）。冻结期间发往主窗口的 `WM_KEYDOWN` 直接吞掉返回 `true`，`DispatchShortcut` 与 `MoveFocus` 也直接拒绝返回 `false`。
- 宿主在创建窗口后订阅本会话 WTS 通知并在销毁时注销，服务不可用时仍支持 `HandleSessionEvent`。锁定和断开连接分别记录，控制台或远程会话重连不会解除仍然生效的锁定。
- **解锁/重连时**：两种挂起原因均消失后清除 `sessionSuspended`；仅当 `win32.Active() == w.hwnd`（该窗口**已经是**当前线程活动窗口）时恢复到 `sessionSavedFocus`（目标子 `Edit` 仍可见/挂载/未停放则 `SetFocus` 到子 HWND；自绘控件仍存在于当帧命中区则恢复其 `focus` 并 `focusTarget`）。若窗口非活动，**绝不主动抢前台或焦点**。
- 全程不调用 `LockWorkStation`、不切换桌面、不断开或重连真实 RDP 会话；隔离测试用真实 `SendMessage(WM_WTSSESSION_CHANGE)` 或方法调用注入状态码。

---

## 7. 自动化实测与未实测边界汇总（P36 必测映射）

### 7.1 已自动化实测（隔离桌面，amd64 与 386 双架构均通过）

| 必测顶层测试（全模块唯一定义） | 实测范围与关键读数/证据 |
| --- | --- |
| `TestP36ProviderABI`（`host`） | 双架构 `UIAVariant`（24/16 字节）与 `UIARect`（32 字节）尺寸；根 Simple/Fragment/FragmentRoot 三接口指针互异且交叉 QI 身份一致、`IUnknown` 指针唯一；QI 未知 IID `E_NOINTERFACE`、nil IID/out `E_POINTER`；根与子的 `Navigate`、根 `GetRuntimeId` 空指针与子节点 SAFEARRAY/`GetEmbeddedFragmentRoots` 空数组/`SetFocus` `E_NOTIMPL`/BSTR `VariantClear`/`get_HostRawElementProvider`；`ElementProviderFromPoint` 双精度小数边界命中（`boundary-0.25` vs `boundary+0.25`）与负坐标 `-100.25` 不被整数截断、点外 `S_OK+NULL`；原生 Grid/GridItem vtable 槽位与 `ContainingGrid`；`GetFocus` 命中聚焦节点/无聚焦返回 NULL；销毁后 4 线程 1800 次迟到调用不阻塞（<5s）且 0 次意外成功，最终 COM 引用释放后存活 provider/proxy 精确回基线 |
| `TestP36ClientTree`（`uitest`） | 隔离桌面真实 HWND + 独立持久 COM MTA 客户端线程 + UI 消息泵轮询限时步骤：系统 `IUIAutomationTreeWalker` 根到子、兄弟/父级、按钮名与 `ControlType`、`Enabled=false` 禁用态、裁剪后 `BoundingRectangle`、RuntimeId 唯一性、命中测试、节点级 `HasKeyboardFocus` 随真实点击移动、遮挡恢复、隐藏与销毁后 held proxy 行为（隐藏时 `propHR=0x80040201`，销毁后 `nameHR=0x80040201`）；walker 与 `FindAll` 自定义标签各恰好 5 次（子树共 7 节点 = 5 自定义 + 2 原生 HWND Edit，原生 Edit 未重复、业务哨兵文本 0 泄露），最终 COM `Release` 引用归零 |
| `TestP36VirtualTable`（`uitest`） | 1,000,000 行计数源（非连续 `RowKey = 3*i+17`）：1M 与 1000 行在固定视口下子树节点数完全一致（实测 66 个节点）；真实客户端 `GetCurrentPatternAs(Grid/GridItem)` 与 `GetCurrentPropertyValue` 双路径读取行列总数、绝对 `Row` 与非隐藏 `Column` 序、`RowSpan/ColumnSpan=1`、`ContainingGrid`（`CompareElements` 与 `CompareRuntimeIds` 双验证）；离屏未物化 `GetItem` 实测 `hr=0x0, out=0`（`S_OK+NULL`），越界 `GetItem` 返回负 HRESULT；滚动（Offset=500,000）、隐藏列、列重排后索引正确；排序交换两行后稳定行键的 cell RuntimeId 不变而 `Row` 变为新绝对索引；nil 回调回退纯索引标签且无 `CELL_BODY` 泄露；语义查询前后 `RowKey`/`CellText` 读取计数增量为 0 |
| `TestP36FocusAndConflicts`（`host`） | 同作用域大小写规范化冲突返回 `*ShortcutConflictError`（`errors.As`）且保留旧绑定、同 `Target+Command` 幂等、三作用域同组合独立、`Unregister`/`ClearScope` 隔离、纯修饰键与零命令拒绝；真实 `WM_KEYDOWN` Tab 顺序 `[9101 9102 9103 9104]`、Shift+Tab 反向 `[9103 9102 9101]`；禁用/移除跳过；方向键四向移动、边界不绕回、`KeyView` 消费优先；Enter/Space 非 repeat 单次与 repeat 抑制；浮层内 `MoveFocus` 不出界、浮层 Esc 关闭并还原锚点且不触发底层激活/KeyView；组合态 IME Esc 优先于 KeyView 且不污染模型；模态 Esc 先由 `KeyView` 消费再关闭模态并恢复 owner 可用；真实 `SetKeyboardState` Ctrl 下 `Ctrl+K` 一次按键只触发当前作用域一条命令（非重复 `Key` 不重复触发）、跨作用域切换与跨窗口独立 |
| `TestP36HighContrast`（`uitest`） | `ContrastRatio` 黑白 `21`、对称性与自反 `1`；浅/深 `DefaultTheme` 上 `HighContrastTheme` 映射与 WCAG 对比度阈值；注入 `HighContrastQueryFunc` 开关与 `ok=false` 失败回退；未跟踪窗口对系统消息 0 查询；`WM_SETTINGCHANGE(0x1A)`/`WM_SYSCOLORCHANGE(0x15)`/`WM_THEMECHANGED(0x31A)` 均触发重新查询；96/144/192 DPI 与浅/深双底主题下 `w.Snapshot()` 像素实测普通框 1px、聚焦框厚度 `2/3/4` px 及角标、选中厚引导条、错误框与角标像素颜色全部符合预期；`DisableHighContrast` 后停止响应系统消息 |
| `TestP36IMESessionRecovery`（`host`） | **合成 `WM_IME_*` 消息序列注入真实原生 EDIT HWND**（`0x10d`/`0x10f lp=8`+`SetText` 预编辑/`0x10f lp=0x800` 结果/`0x10e` 结束）：预编辑不进模型、组合 Enter 不提交、组合 Esc 取消不触发 `Cancel` 命令且还原原生文本；结果提交后单次 Enter（含 `WM_CHAR` 对）只提交 1 次；`96/144/192/96` DPI 下 `IMECandidateBounds` 均可用且完整矩形落在 `WorkArea` 内（如 96 DPI `(941,603 140x44)`）；焦点转移到 `ES_READONLY`（样式位 `0x800` 已核实）Edit 结束源组合并只提交源模型一次、只读文本对 `WM_CHAR`/Esc 完全不变；`WM_WTSSESSION_CHANGE` 锁屏(7)/解锁(8)、RDP 断连(4)/重连(3) 冻结预编辑并回滚原生文本、锁定吞键/禁快捷键/禁移动、解锁在活动窗口恢复焦点、在非活动窗口不抢焦点；卸载重挂 `Edit` 后模型文本保留、候选不可用，最终一次输入提交后 Enter 恰好再增 1 次提交（总 `submits=2`，`vals=[中文 最终一次]`） |
| `TestP36ProviderRelease`（`host`） | 5 轮预热（含持代理路径）后基线 GDI/USER 采样，32 轮实测双窗创建→DPI 切换与导航→跨窗 RuntimeId 隔离→窗内稳定→隐藏/恢复→焦点查询→关闭；其中固定 10 轮跨销毁持有子 Fragment/Simple 与根 FragmentRoot 引用，销毁后 2 线程并发重查全部返回 `E_ELEMENTNOTAVAILABLE`（实测 `800/800`）再 `Release`；每轮后存活 provider、proxy、语义 window state、route 均精确回基线（`0/0/0/0`），终值 GDI/USER 净增长 `≤0`（如 `GDI 3->3`、`USER 12->12`），**全程未调用 `runtime.GC()` 或工作集裁剪** |
| 基准 `BenchmarkP36...`（`host`/`widget`） | `BenchmarkP36SemanticsModes`（`disabled-root-only` 对比 `enabled-build-and-store-16/64`）、`BenchmarkP36TableSourceCounts`（固定视口 `logicalRows1000` vs `logicalRows1000000`）与 `BenchmarkP36TableTreeNodes`（固定视口 `customLabels/indexLabels` × `rows1000/rows1000000`）在双架构均输出 `ns/op`、`B/op`、`allocs/op`（详见交接文件 `HANDOFF.md` 实测表） |
| 既有回归 | `TestP20*`（含示例两个 P20 测试）、`TestEdit*`、`TestOverlay*`、`TestDualWindow*`、`TestTableVirtual*`、`TestWinUISourceGate`、`TestPublicReference`、`TestExternalAccessibility`（外部独立模块复制示例非测试源码执行 `-smoke`） |

### 7.2 尚未实机验证的项目（未声称通过）

- 屏幕阅读器（NVDA、JAWS、讲述人 Narrator、Accessibility Insights）在**真实前台交互会话**中的焦点跟随、朗读、虚拟缓冲区浏览和事件驱动刷新（我们未实现 UIA 事件广播，读屏器主要靠主动重读）。
- 真实微软拼音 / 搜狗等 TSF/IMM 输入法在用户交互桌面弹出的系统候选窗、组合串光标与 `IMECandidateBounds` 的实机像素一致性；自动化测试的 `WM_IME_*` 均为**合成消息注入**（P20 已证隔离桌面 `DefWindowProc` 组合消息能驱动原生 EDIT 的预编辑/结果文本路径，但不等同于真实输入法引擎全流程）。
- 真实 RDP（`mstsc`）连接断开、网络闪断重连、会话锁屏与远程桌面客户端键盘/IME 重定向组合下的系统行为（自动化仅注入 `WM_WTSSESSION_CHANGE` 消息码）。
- 真实系统高对比度主题切换（自动化全程注入查询函数，从未修改系统 `SPI_SETHIGHCONTRAST` 或主题；默认只读系统查询函数 `QuerySystemHighContrast` 已通过 `SPI_GETHIGHCONTRAST`/`GetSysColor` 只读调用存在，但未在用户桌面改设置触发）。
- Win7 SP1 真实机器运行（已按要求做导出函数 `Find()` 守卫降级；Win7 补丁工具链交叉构建与测试属于工具链验证，不等于实机运行）。

---

## 8. 手工复核步骤（须在专用交互会话/测试虚机执行，不在用户工作桌面执行自动化）

### 8.1 读屏器与 UIA 客户端手工复核

1. 在专用测试虚机的**普通交互桌面会话**（非 `RunChecks` 隔离桌面）运行 `go run ./examples/accessibility`（不加 `-smoke`）打开示例窗口。
2. 使用 Windows 自带 **Accessibility Insights for Windows**（或 Inspect.exe）以 **Raw View / Control View** 检查窗口根：
   - 根名称应为 `"P20A 自绘无障碍示例窗口"`；根下应看到自绘操作分组（含 3 个按钮/状态节点）与 `"自绘虚拟表格"`（Table 控件），并且只有**一个**原生 Edit 节点（名称由原生 EDIT 系统提供程序给出，不带自定义名称，也不出现重复项）。
   - 点击自绘按钮后用键盘 Tab/Shift+Tab 和方向键移动焦点：检查目标节点 `HasKeyboardFocus` 是否同步切换（由于我们刻意只读，不响应 `SetFocus` 模式写调用，读屏器自身的“设置焦点”动作预期会收到不支持反馈，需通过鼠标点击或 Tab 导航验证）。
   - 选中表格中任一可见 cell，确认 GridItem `Row`/`Column`、`ContainingGrid` 指向当前表格，且名称仅为示例安全标签。
   - 打开浮层或滚动表格后点击刷新/重新聚焦：确认被遮挡或离屏项状态符合第 3.1 节说明。
3. 可选 NVDA/讲述人实测：开启 NVDA 后鼠标移动到自绘按钮与表格单元格上听名称朗读，并用 Tab 键切换焦点；记录因缺少 UIA 事件/Invoke 模式导致的读屏器交互限制（预期：能读静态名称与焦点变化，不能通过读屏器默认激活动作触发按钮）。

### 8.2 中文输入法手工复核

1. 在同一专用交互会话中打开示例窗口（或业务窗口），切换到微软拼音输入法，点击原生 Edit 使其获得系统输入焦点。
2. 输入拼音形成预编辑串：检查候选窗是否出现在插入符附近且不超出屏幕工作区（应用若调用 `w.IMECandidateBounds` 放置自绘辅助提示层，也应落在工作区内）；此时 `Edit.Value` 在提交前不应变成拼音预编辑字母。
3. 组合期间按 `Enter`（确认拼音/数字英文上屏）与 `Esc`（取消组合）：确认未误触发外层表单 `Submit`/`Cancel` 快捷键、未把取消的预编辑串留在模型中。
4. 组合未结束时 Alt+Tab 切到别的窗口再切回，或点击同窗口另一个输入框/自绘按钮：确认组合按系统规则结束或取消，已提交文字不重复提交一次。
5. 在只读 `Edit`（`ReadOnly: true`）聚焦时尝试中文输入：确认预编辑不会改写只读文本与模型值。
6. 在窗口底部边缘/多显示器负坐标副屏放置输入框，重复第 2 步，核对候选区域上下翻转与边界钳制。

### 8.3 RDP 手工复核

1. 用 `mstsc` 从另一台机器连接到专用测试虚机并打开示例窗口，开启高对比度预览和 `Ctrl+S` 快捷键提示。
2. 在原生 Edit 组合中文期间直接关闭本地 `mstsc` 客户端窗口（触发远端会话断开而非注销）：稍后重新连接进入同一会话，确认：
   - 窗口恢复可见后未残留半截拼音预编辑文本污染模型；
   - 切回主窗口焦点后可以继续输入中文并正常提交一次；
   - 断连期间远端窗口未执行任何 Enter 提交或快捷键命令。
3. 在会话内按 `Win+L` 锁屏再解锁，重复确认无吞字、无重复提交、焦点不串到其它窗口。
4. 如业务同时订阅 `WM_WTSSESSION_CHANGE`，确认宿主自身的冻结恢复不会与业务自绘会话提示冲突。

---

## 9. 补充实机说明

- **Win7 SP1**：UIA 子树使用 `IRawElementProviderFragment*` 等 Windows 7 起就存在的 UIA Core 接口，系统导出仍通过 `NewLazySystemDLL` + `Find()` 守卫，任何入口缺失都会回退到系统默认 `WM_GETOBJECT` 处理。`go-win7` 补丁工具链验证仅证明构建与补丁运行兼容，实机仍需单独确认。
- **系统高对比度实机行为**：若应用调用 `w.EnableHighContrast(fallback)`（不传 `SetHighContrastQueryFunc`），在 Windows 设置中切换高对比度主题会触发 `WM_SETTINGCHANGE`/`WM_SYSCOLORCHANGE`，宿主只读重新查询并切换语义主题；设置还原后自动回到 `fallback`。默认主题未被改动的窗口完全不响应这些消息。
