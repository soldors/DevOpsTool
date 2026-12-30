# P22 多窗口布局保存与跨屏恢复（WINDOW_STATE）

本文对应 **P22（多窗口布局保存与跨屏恢复）** 分支交付：

- 修复既有放置函数的 `int32` 溢出与 `GetWindowPlacement` 坐标/状态误读；
- 提供显式、可选、按稳定逻辑键区分的 `WindowState` 记录与「采集 / 为 `Options.Placement` 还原 / 已打开普通窗口手动重检」公开入口；
- 显示器采集与纯几何计算分离，全部几何在 `int64` 域计算；
- 新增独立示例 `examples/workspace/`（双普通窗口 + 版本化 JSON + 活动页状态 + 原子安全替换）；
- **不改** `Placement`/`Options` 公开布局，**不改** `host/app_windows.go`（与 P20 宿主改动零冲突），框架**不写**用户目录或注册表，**不改变**真实显示器设置或进程全局 DPI，**不自动**挂接 `WM_DISPLAYCHANGE`/`WM_SETTINGCHANGE`（只给集成人最小接线差异）。

---

## 1. 公开 API 一览与既有行为兼容

| API | 类型/签名 | 说明 |
| --- | --- | --- |
| `WindowStateVersion` | `const = 1` | 当前 `WindowState` 记录版本号 |
| `MonitorArea` | `struct { Bounds, WorkArea gfx.Rect; DPI int32; DeviceName string; Primary bool }` | 纯几何输入的一台显示器信息（物理像素工作区/边界、DPI、可选设备标识、是否主屏） |
| `WindowState` | `struct { Version int; Key string; Normal Placement; RefWorkArea gfx.Rect; DPI int32; Maximized bool; MonitorID string }` | 显式可选的窗口布局记录。`Normal` 为普通还原矩形（物理屏幕像素，`Normal.Maximized` 恒 false）；`RefWorkArea` 为保存时参考工作区（物理像素）；`DPI` 为窗口当前有效 DPI（与 `Window.DPI()` 一致）；`Maximized` 为恢复最大化标记；`MonitorID` 为可选显示器标识（如 `\\.\DISPLAY1`） |
| `(*WindowState).Validate() error` | 方法 | 校验版本、非空 `Key`（≤128 字节）、正 `Normal` 尺寸且不溢出 `int32` 右边/下边、非空 `RefWorkArea`、`DPI` 在 `1..4096` 内 |
| `(*Window).CaptureWindowState(key string) (WindowState, bool)` | 方法 | 从窗口采集当前布局状态（UI 线程调用）。支持普通、最大化、最小化与 `Hide()`（托盘式隐藏）状态，永远保存有效普通还原矩形，不写最小化占位坐标或最大化铺满矩形 |
| `(*WindowState).RestorePlacement(minWidthPx, minHeightPx int32) (Placement, bool)` | 方法 | 采集当前已连接显示器并解析为下一次 `Options.Placement` 的值。`ok=false` 表示记录无效或无可靠目标工作区，调用方应保持 `Options.Placement == nil` 使用原默认定位。`minWidthPx/minHeightPx` 为目标物理像素最小尺寸（传 `0` 表示仅要求不小于 1px），负数非法 |
| `ResolveWindowStatePlacement(st WindowState, monitors []MonitorArea, minWidthPx, minHeightPx int32) (Placement, bool)` | 包级纯函数 | 纯几何解析（不调用 Win32、不改 DPI），便于用模拟拓扑独立测试 |
| `RecheckWindowPlacement(current Placement, monitors []MonitorArea, minWidthPx, minHeightPx int32) (Placement, bool)` | 包级纯函数 | 纯重检几何。`ok=true` 表示需要修正且目标矩形与当前不同；`ok=false` 表示仍在合理位置/无需修正/无可靠工作区 |
| `(*Window).RecheckPlacement(minWidthPx, minHeightPx int32) bool` | 方法 | 对已打开的普通窗口做显式重检，仅在真正修正时返回 `true`。不会抢焦点、激活或显示隐藏窗口、改变 Z 序或最大化状态 |

兼容性保证：
- `Placement` 结构体字段与布局零改动，仍为物理屏幕像素与窗口外框尺寸（`Maximized` 保留还原矩形）。
- `Options` 公开字段与零值语义零改动；未调用新接口的窗口与未传 `Options.Placement` 的窗口定位逻辑完全不变。
- `clampPlacement` 对常规合法输入的钳制行为与原来一致（既有 `TestWindowCursorTopMostIconAndPlacement` 原样通过）。

---

## 2. 接入示例

### 2.1 应用层最小接入

```go
const editorKey = "main-editor" // 调用方稳定的逻辑键，不用 HWND、窗口标题或数组序号

// 保存时机完全由调用方决定（退出按钮、显式菜单命令、定时器或用户确认关窗等）：
st, ok := w.CaptureWindowState(editorKey)
if ok {
    // 应用层自行序列化 st（WindowState 带 json tag，可直接 encoding/json）。
    // 框架不写任何文件、注册表或用户目录。JSON 里只有几何、逻辑键与版本标记，
    // 不含凭据、编辑正文或业务数据。
    data, _ := json.Marshal(st)
    _ = data
}

// 下次打开窗口时为 Options.Placement 还原：
opts := host.Options{Title: "编辑器", Width: 960, Height: 640}
// stLoaded 由应用层从自有存储读取（例如 encoding/json 反序列化后用 stLoaded.Validate() 校验）：
var stLoaded host.WindowState
if err := json.Unmarshal(savedJSON, &stLoaded); err == nil && stLoaded.Validate() == nil {
    if p, okR := stLoaded.RestorePlacement(0, 0); okR {
        opts.Placement = &p // 值拷贝，物理屏幕像素
    }
}
// 若 !okR（版本不符/尺寸或 DPI 非法/当前显示器拓扑无可依托工作区），opts.Placement 保持 nil，
// 自动走 WinUI 原有默认居中与层叠定位。

// 已打开的窗口在副屏移除 / 工作区变化 / RDP 分辨率缩小后由应用显式触发重检：
// minWidthPx/minHeightPx 可传按目标物理像素计算的最小宽度高度（例如 240、120，或按 DPI 算好后传入），传 0 仅按工作区钳制。
applied := w.RecheckPlacement(0, 0)
_ = applied
```

### 2.2 `examples/workspace` 运行方式

- 默认（不带 `-state`）：两个独立普通窗口的布局保存在**应用内存**中，完全不写磁盘、不写用户目录；支持按钮「切换活动页状态」「保存」「手动重检两窗位置」「重新打开副窗口」「保存并退出」，副窗口可独立「关闭副窗口」。
- 指定显式路径：`-state <显式文件路径>` 启用版本化 JSON 持久化（示例不自动创建父目录、不猜默认目录；路径请指向调用方明确指定的位置，测试一律使用 `t.TempDir()`）。
- 深色主题：`-dark`。
- 私有桌面自检（不在前台显示）：`.\workspace.exe -smoke`（内部调用 `host.RunChecks(30*time.Second, ...)`，纯内存捕获后关闭窗口并返回退出码 `0`，实测构建与 `-smoke` 退出码均为 `0`）。

示例持久化安全规则（`examples/workspace/persistence_windows.go`）：
- 信封格式 `{version, activePage, windows}`，`version = 1`，`windows` 为 `map[string]host.WindowState`（逻辑键索引，非数组序号），`ActivePage` 演示额外 UI 状态持久化（限制在 `0..1`）。示例 JSON 键名为固定英文字段，窗口内部键为 `"main-window"` 与 `"secondary-window"`，加载时校验 map 键与 `WindowState.Key` 一致。
- 大小上限 **64 KiB**（读：`io.LimitReader` 读 `max+1` 字节，超出即拒绝；写：`MarshalIndent` 后超上限拒绝且不动旧文件）。
- 严格解码：`DisallowUnknownFields()` + 第二次 `Decode` 必须为 `io.EOF`（拒绝尾随垃圾或第二个 JSON 对象）。
- 损坏 / 截断 / 未知版本（信封或单条 `WindowState` 版本不符）/ 非法字段（宽高 `<=0`、DPI 非正或超范围、参考工作区为空、`ActivePage` 越界、map 键与 `Key` 不一致、未知字段）一律安全回退默认状态（`ActivePage=0`、默认窗口定位），加载过程绝不修改原文件。
- 原子替换：在同目录创建隐藏前缀临时文件 `.workspace-state-*.tmp` → 写入 → `Sync()` → `Close()` → `os.Rename`（Windows 底层为 `MoveFileEx(..., MOVEFILE_REPLACE_EXISTING)`，已核对 Go 标准库源码）。
- 写入中途失败、Sync/Close 失败或 Rename 失败：defer 关闭并删除临时文件，**已存在的旧目标文件字节保持不变**。测试用注入 rename 失败和写到一半失败两种 seam 验证了旧文件逐字节不变且目录零临时残留。

---

## 3. 两条专项复现（输入与修复前后对比）

证据日志目录：`D:\Builds\WinUI\P20-P22-339c204b\logs\P22\`。

### 复现 1：`clampPlacement` 用 `int32` 构造候选矩形的 `Left+Width` / `Top+Height` 溢出

- 基线代码（`host/window_extra_windows.go` 原第 24 行）：
  `win32.WorkAreaForRect(gfx.Rect{Left: p.Left, Top: p.Top, Right: p.Left + p.Width, Bottom: p.Top + p.Height})`
  其中 `p.Left + p.Width` 在 `int32` 域相加。
- 复现输入（`TestP22ReproClampInt32Overflow`）：
  1. `Placement{Left: 2147483547, Top: 2147483547, Width: 400, Height: 400}`（`MaxInt32-100`）
  2. `Placement{Left: 2147483637, Top: -300, Width: 20, Height: 50}`（`MaxInt32-10`）
  3. `Placement{Left: 2147483647, Top: 2147483647, Width: 2147483647, Height: 2147483647}`（全 `MaxInt32`）
  4. `Placement{Left: math.MinInt32, Top: math.MinInt32, Width: math.MaxInt32, Height: math.MaxInt32}`
- **修复前结果**（日志 `repro-1-and-2-before-fix.log`，`go test` 真实退出码 **1**）：
  - 输入 1：`int64` 真实右边为 `2147483947`，但基线 `int32` 算出 `Right = -2147483349`（回绕成负值）；输出虽被后续钳制拉回主屏 `(1307,619)`，但传给 `MonitorFromRect` 的候选矩形右边界已变成远负坐标。
  - 输入 2：`int64` 真实右边为 `2147483657`，基线算出 `Right = -2147483639`，导致 `Left=2147483637 > Right=-2147483639` 的**倒置矩形**被传给 `WorkAreaForRect`/`MonitorFromRect`。断言输出：`inverted probe rect passed to WorkAreaForRect: Left=2147483637 > Right=-2147483639`。
  - 输入 3：`Right = -2, Bottom = -2`（`int64` 应为 `4294967294`），发生回绕。
- **修复后结果**（日志 `repro-after-fix.log`，真实退出码 **0**）：
  - 新增纯函数 `placementProbeRect` 在 `int64` 计算后用 `MinInt32/MaxInt32` 饱和截断，保证 `Right >= Left` 且 `Bottom >= Top` 永不倒置。
  - 输入 2 现在 `probe = (2147483637,-300)-(2147483647,-250)`（`Right=2147483647` 等于饱和值），`clampPlacement` 输出 `{Left:2540, Top:0, Width:20, Height:50}`，位于物理工作区 `(0,0)-(2560,1528)` 内且 `Left+Width = 2560` 不溢出 `int32`。
  - 输入 3 `probe` 为 `(2147483547...)` 到 `2147483647` 非倒置矩形，`clampPlacement` 输出 `{Left:2160, Top:1128, Width:400, Height:400}`，右边恰好 `2560` 在工作区内。
  - 同时保证 `clampPlacement` 返回值本身满足 `int64(Left)+int64(Width) <= MaxInt32`，使 `initialBounds()` 中现有的 `p.Left + p.Width`（`int32`）也不会再溢出。
- 测试写法说明：修复前复现版直接断言基线第 24 行 `p.Left + p.Width` 表达式的非回绕性（故以精确数值失败退出 `1`）；修复后正式版改为调用 `clampPlacement` 实际使用的生产纯函数 `placementProbeRect` 并断言 `clampPlacement` 输出物理工作区约束（故退出 `0`），两轮日志与退出码分别完整保留。

### 复现 2：`GetWindowPlacement` 坐标空间与 `Placement` 物理屏幕承诺偏差

- 权威依据（已联网核对原文）：
  - Microsoft Learn `WINDOWPLACEMENT` Remarks：**非 `WS_EX_TOOLWINDOW` 的顶层窗口**的 `ptMinPosition`/`ptMaxPosition`/`rcNormalPosition` 返回的是 **workspace（工作区）坐标**，以工作区左上角 `(0,0)` 为参考；**工具窗（`WS_EX_TOOLWINDOW`）**返回的是 **screen（屏幕）坐标**。MSDN 明确警告把 `GetWindowPlacement` 坐标直接传给 `SetWindowPos` 等屏幕坐标 API 会错位，「如果任务栏在屏幕顶部，保存后再用 `SetWindowPos` 恢复会导致窗口沿屏幕向上爬行（creep up）」。
  - 微软 WinUI `PlacementEx.h` / `Win32Concepts.md`：非工具窗 `rcNormal` 相对屏幕坐标的偏移量为 `workArea - monitorRect`（即 `(rcWork.Left - rcMonitor.Left, rcWork.Top - rcMonitor.Top)`），**不是**直接加 `workArea.Left/Top`（那会在副显示器上重复加显示器原点）；普通恢复态 `NormalPosition` 在无顶部/左侧任务栏时等于 `GetWindowRect`；最小化恢复最大化由 `showCmd = SW_SHOWMINIMIZED` 且 `flags & WPF_RESTORETOMAXIMIZED (0x0002)` 表达。
- 复现 A（真实 HWND 状态误读，隔离桌面直接可复现）：窗口正常矩形放在 `(180,120)` 尺寸 `620×410`，先 `SW_MAXIMIZE` 再 `SW_MINIMIZE`。
  - **修复前**（`repro-1-and-2-before-fix.log`，退出码 **1**）：
    - 最大化铺满外框 `Bounds = (0,0)-(2560,1528)`（2560×1528，DPI 144 物理像素），`Placement()` 正确返回 `620×410`（此项原本对）；
    - 最大化后最小化时 `Bounds` 为最小化图标占位 `(0,1489)-(237,1528)`（237×39），`WP.ShowCmd = 2 (SW_SHOWMINIMIZED)`，`WP.Flags = 2 (WPF_RESTORETOMAXIMIZED)`，`IsIconic = true`；随后 `SW_RESTORE` 实测恢复为最大化（`IsZoomed = true`），但基线 `w.Placement()` 因只看 `ShowCmd == 3 || Zoomed` 而返回 **`Maximized = false`**！断言失败输出：`minimized-after-maximized Placement().Maximized = false, want true`。
  - **修复后**（`repro-after-fix.log`，退出码 **0**）：
    - 最大化后最小化 `Placement()` 返回 `{Left:180, Top:120, Width:620, Height:410, Maximized:true}`，与实际 `SW_RESTORE` 行为一致；
    - 普通态最小化（`Flags=0`）仍返回 `Maximized=false` 与 `620×410` 还原矩形（不泄露 `237×39` 占位坐标）；
    - `Hide()` 隐藏普通窗口并移动后返回精确隐藏位置还原矩形（`240,170 620×410`）；
    - WinUI 模态工具窗（`GWL_EXSTYLE = 0x80` `WS_EX_TOOLWINDOW`）最大化时 `Placement()` 返回 `{Left:260, Top:190, Width:320, Height:220, Maximized:true}`（工具窗不重复加工作区偏移）。
- 复现 B（普通顶层窗 vs 工具窗、任务栏四边/多显示器工作区偏移换算）：
  - 修复规则：普通恢复态（非最大化、非最小化）`Window.Placement()` 直接返回 `GetWindowRect`（物理屏幕像素，零工作区偏移，且隐藏窗口移动后仍准确）；最大化/最小化态取 `GetWindowPlacement.NormalPosition`，对非工具窗加 `workArea - monitorRect` 偏移、对工具窗加 `0`（仅平移一次，不改宽高，结果校验在 `int32` 范围内且不溢出 `Left+Width`）。
  - 纯函数矩阵 `TestP22PureWorkspaceAndScreenRectConversion` 用独立手算覆盖：任务栏在**下/上(48px)/左(80px)/右(100px)**、副屏负原点 `(-1920,-60)` 带顶部任务栏、下方副屏带左侧任务栏、普通窗与工具窗对比及正反往返。例如：任务栏在顶部 `48px` 时，非工具窗 `wp.NormalPosition = (100,72)-(800,572)` 换算屏幕坐标为 `(100,120)` 尺寸 `700×500`；同样工作区下工具窗 `NormalPosition` 已是屏幕坐标 `(100,120)-(800,620)`，保持 `Left=100, Top=120` 不再加 `48`。
  - 当前隔离桌面显示器实测环境说明：本机隔离桌面只有 **1 台显示器**，物理显示器 `2560×1600`、DPI **144**、底部任务栏（启用 Per-Monitor DPI 后物理工作区为 `2560×1528`，左上角 `(0,0)`，`work - monitor` 偏移为 `0`）。因此任务栏在左/上的非零偏移未在真实桌面移动任务栏（规范禁止改真实显示器/系统设置），而由上述纯函数模拟拓扑精确覆盖，并与真实 HWND 在 `DPI=144` 下的物理像素读回交叉验证。另注：若在 `host.Run` 调用 `EnableDPI` 之前调用 `GetMonitorInfoW`，进程尚未设 DPI 感知会读到 96 DPI 虚拟化的 `1707×1019` 工作区（探针日志 `probe-before-fix.log` 曾观察到），所以所有坐标断言均放在 `Run` 内执行。

---

## 4. 生命周期、选择优先级与几何不变量

### 4.1 坐标与 DPI 约定

- `Placement`、`WindowState.Normal`、`RefWorkArea`、`MonitorArea.Bounds/WorkArea` 全部使用**物理屏幕像素**（左上角原点为物理主屏原点，左/上方显示器坐标为负）。
- 采集时保存的 `DPI` 取 `Window.DPI()`（即 WinUI 窗口当前有效 `w.dpi`，随 `WM_DPICHANGED`/`changeDPI` 更新）；纯解析的目标显示器 `MonitorArea.DPI` 由 `GetDpiForMonitor` 采集（`Find()` 守卫），Win7 SP1 无 `GetDpiForMonitor`/`GetDpiForWindow` 时安全回退到 `GetDeviceCaps`/`96`。
- 所有 Win32 扩展均用 `LazyProc.Find()` 守卫（`EnumDisplayMonitors`、`GetMonitorInfoW`、`MonitorFromRect`、`MonitorFromWindow`、`GetDpiForMonitor`），枚举回调 `syscall.NewCallback` 通过 `sync.Once` 全局只注册一次并以 mutex 串行保护复用缓冲，**不会因反复采集而泄漏回调桩**。
- **不修改进程全局 DPI**：从不调用 `EnableDPI`/`SetProcessDPIAware`/`SetProcessDpiAwarenessContext`/`SetThreadDpiAwarenessContext`。测试实测 `GetProcessDpiAwareness` 在采集前后均为 `2 (PROCESS_PER_MONITOR_DPI_AWARE)` 不变。

### 4.2 显示器选择优先级（纯函数）

输入过滤：工作区非空、显示器边界非空、`DPI ∈ [1,4096]` 的显示器进入候选集；若候选集为空或 `WindowState.Validate()` 失败（版本非 1、键非法、尺寸非正、`RefWorkArea` 为空、DPI 非法、min 参数为负），`ResolveWindowStatePlacement` 返回 `(Placement{}, false)`。

1. **优先原显示器**：
   - `MonitorID` 非空且与候选 `DeviceName` 精确相等 → 命中（即使主副屏位置互换、输入切片顺序颠倒也能找回同一逻辑显示器）；
   - 否则 `RefWorkArea` 与候选 `WorkArea` 完全相等 → 命中（同一显示器 DPI 改变而物理工作区不变等场景）；
   - 否则参考工作区中心点落在候选 `WorkArea` 内 → 在候选中取与 `RefWorkArea` 交集面积最大者（平局优先主屏再按输入顺序）。
2. **其次最大可见交集**：保存的普通屏幕矩形与各候选 `WorkArea` 的可见交集面积最大者（面积用 `satMulInt64` 饱和到 `MaxInt64`，极端超大矩形交集相乘不会溢出为负值；平局优先主屏）。
3. **再选最近可用工作区**：当窗口与所有现存工作区可见交集都为 0（例如副屏拔除且参考中心已不在任何现存工作区内）时，按窗口矩形到工作区的 **Manhattan 间距**（水平间隙 + 垂直间隙，`int64` 计算，最大值约 `2^34` 远小于 `MaxInt64`，不会像距离平方那样在 `int32` 极端坐标下溢出 `int64`）选最近工作区；平局优先主屏。

### 4.3 尺寸、位置与防漂移

- 位置（相对工作区原点平移 + 源/目标 DPI 只缩放一次）：
  - `relX = Normal.Left - RefWorkArea.Left`，`relY = Normal.Top - RefWorkArea.Top`（`int64`）；
  - `left = W_new.Left + roundHalfAway(relX * dpiNew / dpiOld)`，`top = W_new.Top + roundHalfAway(relY * dpiNew / dpiOld)`；
  - 负坐标因工作区原点本身为负而自然保留。
- 尺寸：`wantW = roundHalfAway(Width * dpiNew / dpiOld)`（同理 `wantH`），最终 `outW = min(max(wantW, minW), workW)`、`outH = min(max(wantH, minH), workH)`（`minW/minH` 最小取 1）：
  - 同时满足最小值与可用工作区；当工作区比最小尺寸还小时，窗口收缩到工作区尺寸。
- 位置钳位：`left ∈ [W_new.Left, W_new.Right - outW]`、`top ∈ [W_new.Top, W_new.Bottom - outH]`。由于 `outW <= workW`、`outH <= workH`，整个窗口（含顶部标题栏和右上角关闭按钮）完整落在工作区内 → 极小工作区下标题栏与关闭按钮必然可达。
- 防漂移与不被二次搬动：输出矩形位于目标工作区内且 `Left+Width <= MaxInt32`，`Options.Placement` 打开时 `clampPlacement` 对相同工作区不再改变它；`app.open` 内部的 DPI 调整 `win32.Place(h, w.initialBounds())` 也使用同一物理像素矩形，不重复缩放。纯函数重复解析及「解析→模拟当帧采集→再解析」固定点循环 **100 轮**在全部 DPI 组合下严格逐项相等。

### 4.4 已打开普通窗口的显式重检（`RecheckPlacement`）

纯函数 `RecheckWindowPlacement` 的「合理位置」判定（在评估显示器工作区 `W` 上）：
- 窗口顶边中点 `(Left + Width/2, Top)` 落在 `W`（半开区间）内（标题栏可抓取、不在任务栏上方遮挡区或屏幕外）；
- 且 `Width <= W_w`、`Height <= W_h`（尺寸不超单个可用工作区）；
- 且 `Bottom <= W.Bottom`（底边未悬出工作区下缘）。
满足上述条件时**不移动、不缩放**（包括横向跨两台显示器的骑墙窗口只要中心在工作区内也不会被拉回），返回 `(current, false)`。否则在选定目标工作区上仅用当前物理尺寸做 `min`/`max` 钳位与边界收拢（**绝不把当前尺寸乘 DPI 缩放**），若算出的目标与当前完全相等也返回 `false`。

窗口方法 `(*Window).RecheckPlacement` 的额外安全守卫：
- 必须在 `Window` 所属 UI 线程调用；关闭、跨线程调用直接返回 `false`。
- 跳过模态窗口自身（`w.modal()`）、正在显示模态的属主窗口（`w.dialog != nil`）、文件对话框打开中（`w.choosingFile`）、隐藏窗口（`!IsWindowVisible`）、最小化窗口（`IsIconic`）、最大化窗口（`Zoomed`）以及 P14 空闲回收候选（`idleReclaimEligible`）。因此不干扰模态居中、`Show/Hide` 和 P14 回收，也不改变最大化状态。
- 移动/缩放仅调用 `SetWindowPos`，flags 为 `SWP_NOZORDER | SWP_NOACTIVATE | SWP_NOOWNERZORDER`，对无变化的轴附加 `SWP_NOMOVE`/`SWP_NOSIZE`（完全相同直接不调 API），所以不抢焦点、不激活、不改 Z 序、不碰其他窗口。
- 不读写 `w.dpi`、不调用 `changeDPI`、不发送 `WM_DPICHANGED`。修正仅在同一 DPI 工作区内发生时不会触发任何 DPI 缩放；若跨 DPI 显示器自然由 Windows 发送标准一次 `WM_DPICHANGED`。

---

## 5. 支持表与未覆盖边界

| 能力 | 状态 | 说明 |
| --- | --- | --- |
| 既有 `Placement` / `Options.Placement` 兼容与 `int32` 溢出修复 | ✅ 已交付 | 公开布局不变；常规钳制行为不变；极端 `int32` 输入不再构造倒置探测矩形 |
| `Window.Placement()` 物理屏幕还原矩形与普通/最大/最小/隐藏/工具窗区分 | ✅ 已交付 | 非工具窗工作区坐标偏移一次转换；工具窗零偏移；恢复最大化标记识别 |
| 可选 `WindowState` 逻辑键记录、`Validate`、`CaptureWindowState` | ✅ 已交付 | 不用 HWND/标题/序号当身份；调用方决定保存时机；框架不持久化文件 |
| `Options.Placement` 还原入口（纯几何 + 实时采集包装） | ✅ 已交付 | 原显示器→最大可见交集→最近工作区→无可靠工作区返回 `false` 走默认定位 |
| 已打开普通窗口显式重检 `RecheckPlacement` | ✅ 已交付 | 合理位置不动；不抢焦点/激活/改 Z 序/改最大化状态；不碰隐藏/模态/P14；不重复 DPI 缩放 |
| 版本化 JSON 示例（`examples/workspace`）与安全替换/损坏回退 | ✅ 已交付 | 64 KiB 上限、同目录临时文件原子替换、失败保留旧文件并清理临时文件、`t.TempDir` 测试 |
| 自动响应 `WM_DISPLAYCHANGE` / `WM_SETTINGCHANGE` | ❌ 本工单刻意未接入 | 按规范留给集成人接线；最小差异见第 6 节 |
| 跨显示器移动后的 DPI 自动重算、真实热插拔/RDP 连接断开与重连后的系统记忆 | ❌ 未声称支持 | 见第 7 节未实测场景 |
| 虚拟桌面（Virtual Desktop）归属恢复、显示器 `HMONITOR` 持久身份保证 | ❌ 不在范围 | `MonitorID` 使用可选设备字符串标识辅助匹配；不保证跨显卡驱动拓扑变化时 `\\.\DISPLAYn` 编号永不复用 |
| 修改真实任务栏位置/显示器分辨率/主副屏设置、写注册表/用户配置目录 | ❌ 严禁且未做 | 全部测试在隔离桌面，`t.TempDir()` 或内存 |

---

## 6. 供集成人接入系统消息的最小差异（本分支未改 `app_windows.go`）

微软 `Win32Concepts.md` 指出：`WM_DISPLAYCHANGE` 与 `WM_SETTINGCHANGE` 经常成串到达（例如连续拔插两台显示器时），在消息到达瞬间立即由应用自己搬窗，可能与系统自身的迁移搬窗互相干扰并导致窗口落到非预期显示器。因此建议由集成人在 P20 等宿主改动合并之后，统一在 `host/app_windows.go` 的 `dispatch` 中增加**去抖后异步调用 `RecheckPlacement`** 的分支（不要同步立即 `SetWindowPos`）：

调用点位置：`framework/winui/host/app_windows.go` 的 `func dispatch(...)` 中 `switch msg { ... case wmShowWindow: ... }` 同级新增两个分支（常量可写十进制或局部常量，`0x7e` 与 `0x001c` 长度均不触发源码门禁）：

```diff
+ const (
+     wmDisplayChange = 0x7e   // WM_DISPLAYCHANGE
+     wmSettingChange = 0x001c // WM_SETTINGCHANGE
+ )
+
  switch msg {
+ case wmDisplayChange, wmSettingChange:
+     // Let Windows finish its own monitor migration first; debounce bursts on UI thread.
+     // WM_SETTINGCHANGE 的 wp 为 SPI_SETWORKAREA (0x2f) 或相关桌面指标时尤其相关。
+     _ = w.Post(func() {
+         // 可选：应用层如有自定义策略可在此包一层 200~300ms 去抖定时器。
+         w.RecheckPlacement(0, 0)
+     })
+     return win32.Default(hwnd, msg, wp, lp)
```

说明与约束：
- 上面示例用 `w.Post` 把执行推迟到当前系统消息处理之后。若希望在 `WM_DISPLAYCHANGE` 连续到来期间合并多次重检，可在 `Window` 新增私有去抖字段（例如 `recheckGen uint64` / `time.AfterFunc` 触发 `w.Post`）并仅对当前窗口生效，不引入跨窗全局状态。
- `RecheckPlacement` 内部已自行跳过最大化、最小化、隐藏、模态窗口/模态属主，并且不激活、不改 Z 序、不改最大化状态、不重复触发 `changeDPI`，所以窗口正常居中模态和 P14 隐藏/最小化回收不会被打扰。
- 对最小尺寸有要求的应用，把物理像素最小宽高传入 `RecheckPlacement(minWpx, minHpx)`（例如 `w` 的 `MinWidth` 按目标显示器 DPI 换算一次后传入），或在纯函数层用 `RecheckWindowPlacement` 预演。
- 最小化窗口上的还原矩形会在其恢复后再由下一次显式重检或下次启动 `Options.Placement` 修正；需要同时刷新最大化窗口的还原矩形时，应由集成人单独评估（本方法刻意不改最大化状态）。

---

## 7. 测试验证与场景分类

### 7.1 四类验证载体区分（按要求分别列明）

1. **模拟拓扑（纯函数表驱动，期望值独立手算或 `math.Round` 独立计算）**：
   - 双屏左右负坐标（左屏 `Left=-1920`、任务栏顶部偏移 `60`）、上下负坐标（顶屏 `Top=-1080`、左侧工作区偏移 `80`）；
   - 主副屏互换（`MonitorID` 身份匹配，输入切片故意倒序，负坐标平移精确命中新原点）；
   - 拔屏（原 `MonitorID` 消失且参考工作区中心不在任何现存工作区 → 最大可见交集为 0 时选 Manhattan 最近工作区；另有原显示器消失但窗口部分重叠两屏时按最大可见交集选显示器）；
   - 任务栏四边（下/上/左/右工作区偏移、`workspaceToScreenRect` 与 `screenToWorkspaceRect` 普通窗与工具窗对照）；
   - 96/120/144/168/192 DPI 全 25 组源/目标交叉矩阵 + 非整除比例下「解析→模拟再采集→再解析」100 轮零漂移固定点测试；
   - RDP 缩小（`2560×1528 @144` → `1280×720 @96`）、极小工作区（`140×80` 小于最小值 `240×120` → 收缩至工作区使标题栏与关闭按钮完整在内）；
   - 非法版本（`0/2/-1`）、非法尺寸（宽高 `<=0`、`Left+Width` 超 `int32`）、非法 DPI（`0`、负数、`5000`）、空 `RefWorkArea`、空/超长 `Key`、负 min 参数、空或全非法显示器列表全部 `ok=false`；
   - `int32` 极值（`MinInt32/MaxInt32` 工作区原点、`Left+Width` 不溢出 `int32`、`manhattanGapInt64` 在间距 `4,294,965,648` 时不溢出、`satMulInt64(4e9, 4e9)` 饱和到 `MaxInt64` 不绕负）。
2. **合成 DPI 消息**：`TestP22RealThirtyRoundLightDarkAndSyntheticDPI` 向真实 HWND 发送合成 `WM_DPICHANGED`（`wp=192`，`lp` 指向构造矩形），验证 `w.DPI()` 更新为 `192`、`win32.Bounds` 精确等于消息矩形、`Placement()` 返回相同物理尺寸、`CaptureWindowState.DPI == 192`，重复发送同一 DPI 消息幂等不漂移（`144 → 192 → 192` 边界完全不变）。这不是真实显示器 DPI 改变。
3. **真实 HWND（隔离桌面）**：
   - 双独立窗口在浅主题和深主题下分别验证：普通/最大化还原矩形与 `Maximized`、最大化后最小化的恢复最大化标记、普通最小化不取占位坐标、`Hide()` + P14 定时回收（`idleReclaimed=true`、`buffer=nil`）后再 `Show()` 布局不变且 `idleReclaimed` 清除；
   - JSON 序列化往返保持 `WindowState` 相等；单独关闭 `w2`（等待 `<-w2.Done()` 关闭）并用不同标题从 `WindowState.RestorePlacement` 重开恢复精确位置；另开最大化 `WindowState` 新窗口以 `SW_SHOWMAXIMIZED` 最大化展示且保留原还原矩形；
   - 手动重检真实窗口守卫：合理位置不动；离屏窗口移回真实工作区；`win32.Focus()` 前后不变、邻居 `TopMost` 与 `Bounds` 不变；隐藏窗不显示不移动、最小化窗不恢复、最大化窗不还原；模态与模态属主不动且模态关闭后 `owner.dialog` 正常清理；后台 goroutine 调用返回 `false`；
   - 预热 5 轮后 **30 轮**双窗开关、焦点切换、捕获/还原往返、Hide+回收+Show 循环，浅深主题各自测量 GDI 与 USER 句柄：两主题均实测 `GDI 1 -> 1 (delta=0)`、`USER 1 -> 1 (delta=0)`，净增长 `<= 0`。
4. **Win32 封装层与示例文件测试**：`internal/win32` 的 `TestP22Win32MonitorCollectionAndPlacementPrimitives` 在隔离桌面覆盖显示器枚举、工具窗 `WS_EX_TOOLWINDOW` 判定、`MoveResizeWindowNoActivate`、模拟 `EnumDisplayMonitors`/`MonitorFromRect`/`GetDpiForMonitor` 导出缺失时的安全降级与恢复，以及进程 DPI 感知不变。示例测试全部使用 `t.TempDir()` 或纯内存（`package main` 含测试文件均不导入 `internal/win32`、`uitest`、`golang.org/x/sys/windows`），覆盖损坏/截断/未知版本/未知字段/尾随垃圾/超限、注入写中途失败与重命名失败保留旧文件、目录零临时残留、损坏文件加载不覆写、保存失败取消退出与成功保存退出。示例 `TestMain` 为 `host.RunChecks(0, m.Run)`。

### 7.2 正式验收命令实测退出码与日志（`$logDir = D:\Builds\WinUI\P20-P22-339c204b\logs\P22`）

| 命令 | 真实退出码 | 日志文件 |
| --- | --- | --- |
| 干净基线 `.\scripts\test-winui.ps1`（未改生产代码前） | `0` | `baseline-test-winui-clean.log`、`baseline-test-winui-clean-exitcode.txt` |
| 基线定向测试 `go test ... -run '^(TestWindow\|TestDropView\|TestP14Window\|TestTray\|TestPlacement\|TestChildEdit\|TestPublicReference\|TestWinUISourceGate)' ./host ./internal/win32 ./uitest` | `0` | `baseline-targeted.log`、`baseline-targeted-exitcode.txt` |
| 专项复现 1+2（修复前基线代码运行） | `1`（预期失败已保留） | `repro-1-and-2-before-fix.log`、`repro-before-fix-exitcode.txt` |
| 专项复现 1+2（修复后运行） | `0` | `repro-after-fix.log`、`repro-after-fix-exitcode.txt` |
| `go test -count=1 -run '^TestPublicReference$' ./uitest -args -write-public-reference` | `0` | `accept-01-public-reference.log`、`accept-01-reference-diff.log`（`REFERENCE.md` 仅 +40 行本分支声明） |
| 双架构定向 `go test -count=1 -v -run '^(TestP22\|TestWindow\|TestDropView\|TestP14Window\|TestTray\|TestPlacement\|TestChildEdit\|TestPublicReference\|TestWinUISourceGate)' ./host ./internal/win32 ./examples/workspace ./uitest` | amd64 `0`、386 `0` | `accept-02-targeted-amd64.log`、`accept-02-targeted-386.log`、`accept-01-02-exitcodes.txt`（两架构均 `TestP22` 实跑 15 / 通过 15，总 PASS 40 / FAIL 0） |
| `.\scripts\test-winui.ps1`（正式第 1 轮） | `0` | `accept-03-test-winui.log`、`accept-03-exitcode.txt`（双架构全量测试通过，`TestP22` 两架构合计 30 次运行 / 30 次通过） |
| 根目录 `go vet ./...` | `0` | `accept-04-root-go-vet.log` |
| `.\scripts\run-test-hidden.ps1 -run '^(TestUIIsolation\|TestUISpecGate\|TestWinUIModal\|TestAPIEnvBulk\|TestRowDetailModal\|TestDynamicDPI)'` | `0` | `accept-05-run-test-hidden.log`（16 个匹配测试全 PASS，`ok opstool/cmd/opstool 12.854s`） |
| `git diff --check` | `0` | `accept-06-git-diff-check.log`、`accept-04-06-exitcodes.txt` |
| 示例 `go build` 与 `-smoke`（私有桌面自检） | build `0`、smoke `0` | `workspace-smoke-amd64.log`、`workspace-smoke-exitcode.txt`（临时 exe 已删除） |

补充说明（保留早期过程记录、未冒充正式通过）：
- 开工初期在后台启动过一次基线 `test-winui.ps1` 时，并行写入了临时坐标探针文件 `p22_probe3_windows_test.go`，其中一版未修正的常量转换触发 `go vet` 报错导致该次后台基线失败（日志 `baseline-test-winui.log`）。随后已删除全部临时探针文件，在未改生产代码的干净工作树上重跑 `test-winui.ps1` 得 `baseline-test-winui-clean.log`（exit `0`）。正式开发完成后的 `test-winui.ps1` 一次通过（exit `0`），无隐藏失败项。

### 7.3 未实测/需实机覆盖的场景

- **真实显示器热插拔 / 物理拔插线缆 / 显卡驱动拓扑切换**：测试拓扑全部来自纯函数模拟与 Win32 缺导出模拟；未在物理机器上真实拔插显示器（规范禁止更改真实显示器设置）。
- **真实 RDP 会话分辨率动态缩小 / 断开重连**：缩小拓扑用纯函数模拟（`2560×1528` → `1280×720`），未建立真实远程桌面连接做动态缩放测试。
- **真实任务栏在左侧或顶部 / 第三方 dock 工具栏遮挡**：未改动真实 Shell 任务栏位置；非零 `workArea - monitorRect` 偏移由纯函数矩阵与微软 `PlacementEx` 换算公式验证。
- **Win7 SP1 实机/虚机**：所有新增 API 均已 `Find()` 守卫降级（Win7 SP1 无 `GetDpiForWindow`/`GetDpiForMonitor` 时回退 `GetDeviceCaps`/96），代码保持纯 Go 与双架构兼容；未在真实 Win7 SP1 系统上运行（需 XTLS/go-win7 工具链实机回归）。另注意 MSDN 历史文档称旧版 Windows `GetWindowPlacement` 返回 `flags` 可能恒为 0（本机 Win11 实测最小化恢复最大化返回 `flags=2`）：若旧系统在最小化后确实返回 `flags=0`，该窗口在最小化状态下采集到的 `Maximized` 只能反映当前非最大化态，恢复后普通还原矩形仍正确；在 Win7 实机验收时应核对这一项。
- **跨 DPI 混合多显示器下 `Options.Placement` 打开**：解析结果已是物理像素矩形；`app.open` 在 `win32.DPI(h)` 与初始 `w.dpi` 不同时会调用一次 `w.changeDPI` 并按同一 `initialBounds()` 重放一次物理矩形，本分支未改动该既有宿主流程。未在真实双高 DPI 混合显示器上实测窗口边框视觉尺寸，只验证了纯几何与隔离桌面行为。

---

## 8. 待合入 CHANGELOG 摘要（不修改共享 `CHANGELOG.md`）

> 以下条目供集成人合并代码时写入共享 `CHANGELOG.md`（本分支按要求未改 `CHANGELOG.md`、`docs/API.md`）：

- 修复窗口放置细节：`clampPlacement` 改用 `int64` 饱和构造非倒置候选探测矩形，避免 `Left+Width`/`Top+Height` 在 `int32` 极值回绕；`Window.Placement()` 按窗口类型（普通顶层 vs `WS_EX_TOOLWINDOW` 工具窗）正确区分工作区/屏幕坐标（普通态取 `GetWindowRect`，最大/最小化态对非工具窗加一次 `workArea-monitorRect` 偏移），保证返回物理屏幕还原矩形而非最小化占位或最大化铺满矩形，并识别 `WPF_RESTORETOMAXIMIZED` 保留「最小化后恢复最大化」意图。
- 新增可选窗口布局状态记录 `host.WindowState`（版本 1，调用方稳定逻辑键、普通还原矩形、参考工作区、保存时 DPI、最大化标记、可选显示器标识，`Validate()` 校验）与 `Window.CaptureWindowState`、`WindowState.RestorePlacement`、纯函数 `host.ResolveWindowStatePlacement` 和 `host.MonitorArea`；支持原显示器优先、最大可见交集、最近工作区回退与无可靠工作区回退 `Options.Placement` 默认定位，全部 `int64` 计算且不改进程全局 DPI。
- 新增已打开普通窗口显式重检 `Window.RecheckPlacement`（纯函数 `host.RecheckWindowPlacement`）：合理位置与横向跨屏窗不动，不抢焦点、不改 Z 序或最大化状态、不碰隐藏/最小化/模态/P14 回收窗口，不重复触发 DPI 缩放；`WM_DISPLAYCHANGE`/`WM_SETTINGCHANGE` 自动接线留给集成人。
- 新增 `examples/workspace` 示例（双独立普通窗口保存/退出/恢复/手动重检、逻辑键索引的版本化 JSON、活动页状态、64 KiB 上限、同目录临时文件原子替换失败保留旧文件与损坏安全回退）与文档 `docs/WINDOW_STATE.md`。

---

## 9. 新增 `TestP22*` 精确函数名（供集成人登记）

共 **15 个**顶层 `TestP22*` 函数：

### `framework/winui/host`（11 个）

- `TestP22PureWorkspaceAndScreenRectConversion`
- `TestP22PurePlacementProbeRectOverflow`
- `TestP22PureResolveWindowStatePlacementMatrix`
- `TestP22PureDPICrossMatrixAnd100RepeatNoDrift`
- `TestP22PureInt32ExtremesAndOverflowSafety`
- `TestP22PureRecheckWindowPlacementMatrix`
- `TestP22RealTwoWindowLayoutRoundtripAndStateStates`
- `TestP22RealRecheckPlacementGuardsFocusZOrderAndStates`
- `TestP22RealThirtyRoundLightDarkAndSyntheticDPI`
- `TestP22ReproClampInt32Overflow`
- `TestP22ReproWindowPlacementRestoreState`

### `framework/winui/internal/win32`（1 个）

- `TestP22Win32MonitorCollectionAndPlacementPrimitives`

### `framework/winui/examples/workspace`（3 个）

- `TestP22WorkspaceJSONPersistenceFallbackAndRoundtrip`
- `TestP22WorkspaceWriteFailurePreservesOldAndCleansTemp`
- `TestP22WorkspaceExampleTwoWindowSaveExitRestoreRecheck`
