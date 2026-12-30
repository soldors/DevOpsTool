# 中文输入、候选区域与只读无障碍

宿主提供进程内只读语义快照、可选的 UI Automation 窗口根提供程序和输入法候选区域查询。
自绘子节点的 UIA 树遍历、操作模式和事件通知尚未实现。读屏器端到端验证见文末清单。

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
  go build -o D:\Builds\WinUI\P20-P22-339c204b\logs\P20\p20-a11y-example.exe .\examples\accessibility
  & D:\Builds\WinUI\P20-P22-339c204b\logs\P20\p20-a11y-example.exe -smoke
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

| 能力项 | P20A 状态 | 说明 |
| --- | --- | --- |
| 默认关闭、不改变现有 `View`/`Options` | ✅ 已交付并测试 | 默认窗口 0 语义状态、0 每帧语义分配、`WM_GETOBJECT` 走系统默认 |
| 进程内只读快照 `Window.AccessibilitySnapshot()` | ✅ 已交付并测试 | 窗口名、根启用/聚焦、节点稳定 `WidgetID`、粗粒度 `Role`、显式 `Name`、`Enabled`/`Focused`、裁剪后屏幕物理像素 `ScreenRect` |
| 同 ID 跨窗、重复 ID、零 ID、原生 EDIT ID 过滤 | ✅ 已交付并测试 | 重复 ID 先者胜；原生挂载子控件不重复发布 |
| 浮层遮挡、模态禁用、DPI/移动、隐藏/显示/销毁 | ✅ 已交付并测试 | 与当前浮层矩形相交的节点在打开期间不列出；模态期间根与节点禁用；隐藏/最小化快照失效 |
| 系统可查询只读 UIA 根节点 (`IRawElementProviderSimple`) | ✅ 已交付并经真实客户端验证 | 仅显式启用 HWND + `WM_GETOBJECT` `UiaRootObjectId(-25)`；支持 `QueryInterface`/`AddRef`/`Release` |
| 根节点 UIA 属性 | ✅ 已交付 | `Name(30005, VT_BSTR)`、`ControlType(30003, VT_I4=50032 Window)`、`IsEnabled(30010, VT_BOOL)`、`HasKeyboardFocus(30008, VT_BOOL)`、`IsKeyboardFocusable(30009, VT_BOOL)`；其余属性 `S_OK + VT_EMPTY` |
| `get_ProviderOptions` / `get_HostRawElementProvider` | ✅ 已交付 | `ProviderOptions_ServerSideProvider (2)`；宿主 HWND 系统提供程序（`UiaHostProviderFromHwnd`） |
| 无相应系统函数 / 非法请求 / 未启用 HWND 回退 | ✅ 已交付并测试 | `Find()` 守卫 + 模拟缺失导出测试；回退 `win32.Default` |
| 外部 COM 引用在窗口销毁后的安全行为 | ✅ 已交付并测试 | 失效后返回 `UIA_E_ELEMENTNOTAVAILABLE`；跨线程并发读与关窗无崩溃/无脏数据；最终 `Release` 回基线 |
| 子节点 UIA Fragment 树遍历（`IRawElementProviderFragment(Root)`、父子/兄弟导航、子元素 BoundingRectangle） | ❌ 未交付 | 进程内 `AccessibilitySnapshot` 已有节点几何，但尚未向系统暴露 Fragment 树 |
| 可执行 Pattern（`Invoke`、`Value`、`Toggle`、`SelectionItem` 等）与 `SetFocus` | ❌ 不交付（设计排除） | `GetPatternProvider` 恒 `S_OK + NULL`；只读根，不对外提供写/执行接口 |
| UIA 属性变更/焦点/结构事件、自动化通知 | ❌ 未交付（后续扩展） | 快照更新不广播 UIA event |
| 屏幕阅读器（NVDA、讲述人等）端到端可用性 | ❌ **未声明支持** | 需 Fragment 树、Pattern 与事件后才可评估；本轮只验证系统 UIA 客户端 API 读取根属性 |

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

## 7. 尚需实机覆盖的场景（隔离桌面无法验证）

当前测试全部在隔离桌面运行，隔离环境禁用真实前台输入法交互，因此以下项目**尚未实机验证**：

1. **微软拼音（Microsoft Pinyin，Win10/Win11 不同版本）**：真实组合串光标跟随、候选框位于工作区底部/多屏负坐标时的上下翻转表现、中英文切换与 Shift/CapsLock 键态、微软拼音自绘候选 UI 对 `CFS_CANDIDATEPOS` 的响应差异。
2. **搜狗拼音等第三方输入法**：独立结果直发（无 `WM_IME_ENDCOMPOSITION`）、多段预编辑、跨屏拖动后候选框位置与第三方自身候选窗默认定位是否冲突。
3. **远程桌面（RDP / `mstsc` 会话）**：RDP 本地/远程输入法模式切换（`tsclient` 重定向 IME）、DPI 缩放映射变化、网络延迟下 `WM_IME_*` 消息合并/重排、跨会话权限对 UIA 客户端查询的影响。
4. **读屏器与系统无障碍工具**：NVDA、JAWS、Windows 讲述人（Narrator）、Accessibility Insights for Windows 对根节点的名称朗读、`IsEnabled`/焦点状态呈现，以及原生 EDIT 在自绘节点共存时是否朗读正常、不重复。当前**不声称**屏幕阅读器端到端可用。
5. **Win7 SP1 实机/虚机**：已按规范使用 `NewLazySystemDLL` + `Find()` 降级并保证 `GOARCH=386/amd64` 编译测试通过；未在真实 Win7 SP1 系统上运行（Win7 构建需 XTLS/go-win7 工具链）。
