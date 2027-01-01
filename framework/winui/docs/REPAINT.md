# 局部重绘、悬停损害与文字测量复用

本文记录 P26 的渲染契约、实现路径、保守回退审计与优化前后数据。基线为
`ffb7e66cee3e6875550fdf047bf51fa9f9ed9819`，分支为
`perf/winui-p26-paint-ffb7e66c`。除新增 `host.HoverDamageView` 外不改变已有
公共接口或导出字段顺序。

## 1. 悬停损害契约

旧的 `host.View` 语义完全保留。视图可以继续只观察 `Frame.Pointer`，宿主按原
行为在每个鼠标移动消息后全量失效。新能力是显式选择加入的窄契约：

```go
type HoverDamageView interface {
    HoverDamage(from, to gfx.Point) (gfx.Rect, bool)
}
```

- `from`、`to` 是客户区物理像素；调用发生在鼠标移动后、指针状态更新后。
- 返回 `false` 表示请求全绘。
- 返回 `true` 且空矩形，表示该视图的可见内容、命中和光标区都没有变化；宿主
  不提交新帧，只刷新当前光标，命中表和焦点保持自上一完整帧。
- 返回 `true` 与非空矩形表示所有可能变化的像素范围，必须同时覆盖旧位置与新
  位置（例如旧按钮清除悬停、新按钮显示悬停）。宿主把矩形钳制到客户区，再向
  四周扩大 2 物理像素覆盖抗锯齿边缘。
- 宿主不使用“鼠标仍在同一个命中 ID 内”来跳过移动；同一按钮内的每次移动仍
  调用 `HoverDamage`，因此命中区外的准星、读数、提示和自绘都由视图决定。
- 进入/离开客户区、宿主标题栏/标题栏按钮、宿主边框、跨越已挂载原生子窗的
  裁剪区、按键按住或拖拽、遮罩浮层、模态/文件对话框、未实现该接口的视图、
  已挂起的全量失效，均保守走全绘，不调用该接口。

`examples/monitor` 只在概览页接入：顶栏按钮、选项卡和四张图表卡片就是上一帧
真实绘制的矩形；两个位置的命中矩形取并集。跨按钮会同时重画旧按钮和新按钮，
清除旧悬停并画出新悬停；图表移动只重画该卡片。进程页包含行悬停、表头排序、
滚动条和原生 EDIT，明确返回 `false` 全绘。

## 2. 局部帧与裁剪

`Window.draw` 现在把 `WM_PAINT` 的脏矩形作为**绘制裁剪**：

1. `Invalidate()` 总是全量并设置 `paintFull`。后到的局部请求不会清除它；
   `InvalidateRect` 也只扩大原生更新区，不会缩小已有更新区。
2. 局部请求先钳制到客户区。多个请求由原生更新区合并，`BeginPaint` 给出包围
   矩形后再钳制一次；两个独立区域会合并为同一帧而不是丢帧。
3. 任何一次局部帧都会完整执行 `View.Draw`、宿主 chrome、`finishChildren`、
   `finishInput` 和 UIA 发布：命中、键盘焦点、子窗登记/位置/焦点、光标区、
   定时器和嵌套 `WithClip` 不因少画像素而省略。
4. 绘图 DC 用 `SaveDC`/`IntersectClipRect` 收缩到脏区；`WithClip` 仍只收缩
   逻辑视口并影响命中，它在这个基础 DC 裁剪之上再保存/恢复。逻辑视口
   `Frame.Bounds`/`ClipBounds` 不因脏区改变。
5. 直接写 DIB 的 CPU 路径必须同时遵守逻辑视口和绘制脏区：`fillOpaque`（玻璃
   实色填充）、`TextAlphaClipped`/`TextWrappedAlphaClipped`、玻璃背景清屏
   `clearPixelsRect` 都按脏区计算交集并只写这些像素。`Image`、`Raster` 与
   `IconCache` 经 DC/AlphaBlend 输出，由 DC 裁剪约束；`Snapshot` 只读缓冲并
   单独打印子窗。审计允许目录内没有发现其它绕过 DC 裁剪的 DIB 写入路径。
6. DIB 被重建（首帧、尺寸变化、DPI/主题重建、隐藏回收后首帧）时强制全绘。
   若 `SaveDC`/裁剪失败或没有缓冲可直接复用，也回退全绘。全绘与局部帧的
   `Present(dest, dirty)` 仍只复制脏矩形。
7. `Snapshot` 在局部帧后仍复制完整缓冲（其余像素来自上一完整帧），所以与强制
   全绘逐像素一致；空闲回收后的隐藏/最小化快照仍按原 P14 语义重建临时帧。

### 场景审计

| 场景 | 行为 | 覆盖 |
| --- | --- | --- |
| 首帧 / 新缓冲 | 全绘；初始化完整窗口 | `TestP26HoverDamageMatrixDPIThemeBackdrop` |
| 尺寸 / DPI | 全量失效，新客户区重建缓冲并全绘 | `TestP26...Matrix`、`ConservativePathsAudit` |
| 主题 / 材质 / 标题 | 全量失效并重建字体/图标或背景 | `TestP26ConservativePathsAudit` |
| 显隐 / 最小化 | 不因动画定时器或悬停移动调用 `Draw`；恢复首帧全绘 | `TestP26HiddenMinimizedAndThirtyRestores` |
| 空闲回收 / 重建 | 释放缓冲、光栅、图标；字体与测量缓存保留；恢复重建首帧 | `TestP26HiddenMinimizedAndThirtyRestores`、P14 |
| 滚动 / 滚轮 | `Wheel` 后全量失效 | `TestP26ConservativePathsAudit`、`BenchmarkP26Scroll` |
| 拖拽 / 捕获 | 按下、拖拽中、捕获丢失全绘；不调用悬停损害 | `TestP26ConservativePathsAudit`、P18 |
| 模态 / 浮层 | 打开、导航、关闭全绘；遮罩期间指针移动全绘 | `TestP26ConservativePathsAudit`、P20 |
| `Frame.Notice` 变化 | 视图自身改变通知后走 `Invalidate()`；子窗裁剪变化由 `finishChildren` 触发全量 | `feedback_windows_test`、`interaction_regression_windows_test` |
| 原生子窗移动 / 刷新 | 仍每帧 mount；位置/裁剪变化会额外全量失效 | `TestP26ChildFocusUIAAndNestedClipSurvivePartial`、`Child*` |
| WakeAt / 动画 | 局部帧仍执行 `WakeAt`；隐藏/最小化期间不重建 | `TestP26Child...`、`TestP26Hidden...` |
| 关窗 / 重开 | 关闭释放字体、图标、光栅、缓冲；测量缓存随 `FontSet.Close` 清空并注销句柄路由 | `gfx` P26 用例、P14 |

## 3. 窗口级文字测量复用

只缓存实测重复出现的短字符串单行/折行测量：

- 缓存属于每个 `FontSet`（即每个窗口，DPI/质量变更或关窗重建），不保存全局
  尺寸表；`Font` 仍是原来的两个 HFONT 值。`FontSet` 自己保存
  `font handle -> FontSet` 路由，只用于把已有的公开 `Font` 找回所属窗口，
  路由随 `FontSet.Close` 删除。
- 键包含主字体句柄、回退字体句柄、DC、DPI、质量、单行/折行模式与折行宽度；
  因此具体字体、回退、DPI、质量及布局约束均参与键。
- 容量固定为 256 条，环形淘汰；只接受不超过 128 字节的字符串，即最多保留
  约 32 KiB 文本。插入时 `strings.Clone`，不会让短子串钉住长行缓冲。
- 过长字符串仍照常直接测量但不缓存。独立 `CreateFont` 创建的 `Font` 没有
  `FontSet` 路由，保持不缓存。空/无效字体、空文本、无效宽度保持原提前返回。
- 缓存命中时直接读取内存中的尺寸。未命中时调用原 GDI 测量路径后写入。
  只有测试或基准显式重置统计时才启用进程内测量和重绘计数。
  没有公开调试计数器。

## 4. 优化前后对照

环境：同一台机器、Intel i7-12700H、Windows 隔离桌面、`go1.26.1 windows/amd64`、
`CGO_ENABLED=0`、`GOWORK=off`。优化前后使用同一个 `p26View` 夹具、同一指针
轨迹和 `-benchmem -benchtime=300ms`。宿主基准窗口为 720×520 逻辑尺寸；测试
桌面初始 DPI 为 144，客户区 1080×780 = 842400 物理像素。`ns/op` 仅作趋势
报告，门禁使用像素与计数断言。

### 宿主帧基准（`./host`）

| 场景 | 基线 ns/op | 优化后 ns/op | 绘制像素 前→后 | 全帧像素 | GDI 测量未命中 前→后 | B/op 前→后 | allocs/op 前→后 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkP26StaticFullRedraw` | 2132091 | 1693821 | 842400 → 842400 | 842400 | 4 → 0 | 5915 → 5842 | 248 → 238 |
| `BenchmarkP26SameButton` | 1928668 | 982458 | 842400 → 8575 | 842400 | 4 → 0 | 6021 → 5696 | 256 → 252 |
| `BenchmarkP26CrossButton` | 2081332 | 959658 | 842400 → 17664 | 842400 | 4 → 0 | 6068 → 5671 | 257 → 252 |
| `BenchmarkP26LeaveClient` | 1868908 | 1635163 | 842400 → 842400 | 842400 | 4 → 0 | 5996 → 5866 | 254 → 244 |
| `BenchmarkP26ChartHover` | 1865681 | 1378213 | 842400 → 369499 | 842400 | 4 → 0.008/op | 6112 → 6016 | 259 → 256 |
| `BenchmarkP26Scroll` | 1929817 | 1596892 | 842400 → 842400 | 842400 | 4 → 0 | 5949 → 5843 | 252 → 243 |
| `BenchmarkP26Animation` | 1973262 | 1608877 | 842400 → 842400 | 842400 | 4 → 0 | 5874 → 5782 | 247 → 238 |
| `BenchmarkP26HideRestore` | 5433554 | 3921344 | 842400 → 842400 | 842400 | 4 → 4 | 99322 → 99986 | 312 → 318 |

同按钮移动的绘制/呈现区域从 842400 降到 8575 像素（约 1.0%），跨按钮为
17664 像素（约 2.1%）；`paint-px/op` 与 `present-px/op` 一并下降，且
`TestP26HoverDamagePartialFrameAndPixelEquivalence` 在 `Draw` 内用
`GetClipBox` 断言 DC 实际裁剪到该损害区，证明减少的是绘制而非只缩小复制。
跨出客户区、滚动、动画、隐藏恢复与全量静态刷新仍走全帧，保持保守语义。
隐藏恢复的四次测量未命中来自回收后重建窗口字体之前没有可复用的上一帧测量，
这是重建首帧的预期成本。

### 文字测量基准（`./gfx`）

| 场景 | 基线 ns/op | 优化后 ns/op | GDI 未命中 前→后 | B/op 前→后 | allocs/op 前→后 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkP26TextMeasure/ascii-short` | 6179 | 45.89 | 1 → 0 | 88 → 0 | 3 → 0 |
| `BenchmarkP26TextMeasure/cjk-mixed` | 8241 | 43.87 | 1 → 0 | 88 → 0 | 3 → 0 |
| `BenchmarkP26TextMeasure/wrapped-short` | 61091 | 45.98 | 1 → 0 | 144 → 0 | 3 → 0 |
| `BenchmarkP26TextMeasure/long-uncached` | 9861 | 9165 | 1 → 1 | 360 → 360 | 3 → 3 |

长文本按设计不缓存，前后均在 GDI 路径且容量不增长；短字符串重复命中不分配。
`TestP26TextMeasureCacheCapacityIsolationAndCleanup` 断言 256 条/128 字节上限、
子串克隆（不共享大缓冲存储）、两窗独立缓存以及关闭后路由/条目清空。

### 双架构与资源

- amd64/386 的 `TestP26*` 全部执行通过；386 隐藏恢复 30 轮：
  GDI 48→48、USER 41→41、DIB 3395520→3395520 字节；amd64：
  GDI 53→53、USER 42→42、DIB 3395520→3395520 字节（未强制 GC；Go 堆原始
  采样在无强制回收下会随测试分配增长，仅记录不据此判断 GDI/USER 泄漏）。
  实际日志见任务日志目录的最终双架构定向日志。
- 96/120/144/168/192 DPI、明暗两主题、实色/玻璃（`BackdropMica` 生效路径）
  与 `BackdropBlur` 回退着色均由 `TestP26HoverDamageMatrixDPIThemeBackdrop`
  逐像素对照强制全绘；两窗隔离与关窗后存活窗口由
  `TestP26DualWindowIsolation` 覆盖。
- 真实示例路径由 `examples/monitor` 的 `TestP26MonitorHoverRealPath` 驱动：
  真实窗口消息下同按钮局部帧、跨按钮旧/新悬停清除更新、图表卡片局部帧均与
  强制全绘逐像素一致，所有变化像素都落在示例返回的损害区内，进程页
  `HoverDamage` 明确返回 `false`。结合 `host` 测试对同一引擎的
  `GetClipBox`/绘制像素计数断言，示例路径减少的是绘制与合成工作，而不只是
  `Present` 的复制区域。

## 5. 验证边界

- 隔离桌面无法真正合成 DWM 玻璃，因此玻璃覆盖走宿主现有 `effectiveBackdrop`
  的内部强制路径；`BackdropBlur` 回退着色也按该路径验证，未替代真实桌面目测。
- 实机多显示器跨屏 DPI、真实 DWM 材质、真实交互式 IME、输入桌面焦点归属不在
  本轮自动化范围；合成 `WM_DPICHANGED` 覆盖了 96–192 DPI 的字体/缓冲重建。
- monitor 进程页保守全绘，未把其行/表头/滚动条逐项纳入局部契约；其它业务视图
  需自行实现并审计 `HoverDamageView`，未实现者保持旧的每次移动全绘语义。
