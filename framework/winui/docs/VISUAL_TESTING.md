# P28 自动化视觉与布局质量门禁

本文档说明 `framework/winui/uitest/visual_windows.go` 的显式布局/像素断言契约，以及
`uitest/p28_*_windows_test.go`、`cmd/opstool/p28_*_windows_test.go` 中的正反例、
真实宿主矩阵、失败证据和验收方法。P28 不修改任何生产界面、渲染、控件、主题或门禁源码。

## 1. 坐标、矩形与可见性

`uitest.VisualScene` 是一组可复用的显式断言输入，至少包含稳定场景名 `Name`、坐标单位
`Units`、`DPI`、`Theme`、`Accent` 和根区域 `Bounds`：

- `Units` 只能是 `physical-pixel`（真实截图/宿主物理像素）或 `dip`（逻辑像素）。
  一个场景内所有矩形、间距和字体度量使用同一单位；跨 DPI 的物理像素换算使用
  `uitest.VisualDipToPixels`（与 `host.Frame.Px` 相同的 `(dip*dpi+48)/96` 舍入）。
- `uitest.VisualRect` 为**左上原点、半开区间** `[Left, Right) × [Top, Bottom)`。
  右/下边界不属于矩形；只有正宽高才算有效。两个矩形仅在边/角相接时是**相邻**，
  `Intersects` 为 false，`MinGap` 为 0；正面积交集才叫**重叠**。
- `VisualContainer` 是父区域（`Parent` 可嵌套），`Clip=true` 会把后代的可见区裁剪到
  其 `Bounds`。`VisualNode.Parent` 指向容器或默认 `root`（`Bounds`）。
- 每个 `VisualNode` 描述：稳定控件 `ID`、父区域、类型 `Kind`、逻辑布局矩形
  `Layout`、可选局部裁剪 `Clip`、`Visible`、`Required` 与 `AllowClip`。检查结果
  `VisualReport.Nodes` 记录计算后的 `EffectiveClip`、`Clipped = Layout ∩ EffectiveClip`
  和 `ClipState`（`visible` / `legal-clip` / `legal-hidden` / `unexpected-clip` /
  `out-of-bounds` / `missing`）。
- `Required=true` 要求控件可见且有完整可见区；`AllowClip=true` 显式表示滚动视口、
  可省略行等**合法裁剪**（包括完全滚出视口后 `Visible=false` 的合法隐藏）。
  没有显式策略却发生裁剪、裁剪后缺失，或逻辑布局越出父区域/场景，会分别报告
  `unexpected_clip` / `missing_control` / `out_of_bounds`。
- 所有可见节点的裁剪后矩形都参与重叠检查，不仅仅同一父区域的兄弟控件。合法叠加
  必须在 `AllowOverlaps` 中显式登记双侧 `A`/`B` 与策略名（如 `overlay`、`tooltip`、
  `shadow`、`icon-overlay`、`caption-control`、`decoration`）并说明原因；未登记的正
  面积交集会被报告 `overlap`，同时给出交集矩形和双方控件 ID。

缺陷类别为稳定字符串：`overlap`、`out_of_bounds`、`min_gap`、`hit_misalignment`、
`text_truncated`、`contrast`、`missing_control`、`unexpected_clip`、`pixel_diff`、
`invalid_scene`。报告先按稳定类别排序，再按发现顺序编排序号，标注图序号与 JSON 的
`defects[].index` 一致。

## 2. 命中、文本与像素规则

- `VisualHitTarget` 是实际启用的命中矩形（数组中靠后的目标在上层）；禁用目标不参与。
  `VisualHitProbe` 在指定点断言命中目标，空期望表示无命中。右/下边界为半开不命中。
  对声明了同名节点的目标，还自动检查目标是否位于该节点当前裁剪后的可见区内，否则
  报告 `hit_misalignment`。
- `VisualTextProbe` 必须携带真实字体度量（`gfx.FontSet.Font(...).MeasureText` 或
  `WrappedHeight`），并声明度量来源 `Source`。默认策略 `required` 要求宽度（折行时
  为折行高度）与有效裁剪都完整容纳文本；`VisualTextEllipsis` 必须同时提供显式
  `Ellipsis`（例如 `…`）才允许省略。省略策略的结果状态为 `allowed-ellipsis`。
  不使用设计令牌推断截断，不对不同机器字体做整图比较。
- `VisualContrastProbe` 在真实渲染图像 `Pixels` 的指定区域内统计**高覆盖**前景和背景
  像素，并计算前景/背景对比度。`Kind="text"` 的默认下限是 **4.5:1**，
  `Kind="graphic"`（控件、重要图标、勾选/复选图形）是 **3:1**；调用 `MinRatio` 只能
  更严格，低于主题下限会报 `invalid_scene`。仅依靠抗锯齿边缘不通过：像素必须达到
  沿背景→前景方向估计的覆盖率阈值（`visualSolidCoverage=0.85`，对 ClearType
  子像素取有效通道均值），且要求至少 `MinSolidPixels` 个高覆盖像素
  （文本默认 4，图形默认 1）；背景也必须有足够的实色像素。低对比色即使有实色像素
  也会报告 `contrast`；只有中间混合色的抗锯齿边缘会因高覆盖像素不足报告 `contrast`。
- `VisualScene.Pixels` 是实际渲染帧（`host.Window.Snapshot()` 或真实 GDI 离屏 DIB），
  `Baseline` 只用于**同环境变体**的约定区域比较。`CompareRegions` 必须显式列出一个
  或多个区域；未声明区域却提供 `Baseline` 会报 `invalid_scene`，禁止整图逐字节比较。
  区域外像素变化被忽略，区域内差异计数超过 `MaxDifferentPixels`（默认 0）报告
  `pixel_diff`。

## 3. 失败证据与输出根

`uitest.CheckVisualScene(scene, reportRoot)` 只在存在缺陷时写出证据；通过的场景不
产生文件。`uitest.VisualReportRoot(t)` 优先使用环境变量 `WINUI_VISUAL_REPORT_DIR`，
否则使用 `t.TempDir()`（仅测试临时目录，不修改 `TEMP`/`TMP`/`LOCALAPPDATA`）。

每个失败场景使用唯一文件名：
`p28-<清洗后的场景名>-<arch>-pid<pid>-<UTC纳秒>-<原子序号>`。写出规则：

- `*.json`：始终写出，包含场景名、架构、单位、DPI、主题、强调色、边界、所有节点
  的逻辑/裁剪矩形与状态、文本/对比度/命中/区域比较结果、缺陷的控件 ID、关联 ID、
  期望、实测、消息和产物路径。
- `*.actual.png`：仅当场景有真实 `Pixels` 时写出，不伪造截图。
- `*.reference.png`、`*.diff.png`：仅当提供同环境 `Baseline` 时写出；差异图只标记
  声明区域内的变化像素。
- `*.annotation.png`：失败时始终写出。有 `Pixels` 时在真实帧上叠加标注，无线索
  时绘制几何画布与网格；不把几何画布命名为实际截图或基准图。标注包含所有节点/
  裁剪框、缺陷红色框/命中十字和缺陷序号。

任何创建目录、PNG 编码或 JSON 写入失败都会进入 `VisualReport.ArtifactError`，
`RequirePass` 会在失败信息中报告，不会静默吞掉。

## 4. 内置夹具与测试

### framework/winui/uitest

- `TestP28VisualLayoutPositiveAndControlledBadCases`
  - 正确对照：半开相邻、合法滚动裁剪、显式浮层/阴影/图标/caption 叠加、半开命中、
    最小间距、必显控件和溢出允许策略，零缺陷零误报。
  - 受控坏例：旧版 180 DIP 详情覆盖 schema（`overlap`）、TLS 警告单行裁短
    （`text_truncated`，真实 `WrappedHeight`）、低对比勾选（`contrast`，含实际
    像素）、按钮碰标题栏（`overlap`）、错位命中（`hit_misalignment`）、越界
    （`out_of_bounds`）、必显隐藏/裁剪，以及浮层/提示/省略策略的显式登记。
- `TestP28VisualFontPixelsTextCheckboxesAndRegions`
  - 真实 `gfx.FontSet` + 离屏 GDI DIB：正常短标签、真实换行 TLS 警告、两种真实勾选
    图形（警告色/强调色深色主题，144 DPI）、Schema/detail 真实字体与约定区域比较、
    底部按钮与滚出视口按钮；含低阈值拒绝和纯 AA 边缘拒绝。
- `TestP28VisualFailureArtifactsUniqueAndWriteErrors`
  - 几何失败只写 JSON+标注（不写假实际图/参考图）；像素失败写实际/参考/差异/标注/
    JSON；通过场景不写；环境变量输出根；同名失败唯一命名；写入失败报告。
- `TestP28VisualControlledEvidenceSamples`
  - 以受控坏例生成可查的样例产物（详见 `$logDir/artifacts`）；这是故意失败的场景
    夹具，测试本身通过。
- `TestP28VisualThirtyRoundHandleStability`
  - 离屏真实字体/DIB 帧先预热，再 30 轮；记录 GDI/USER 净增长、Go 堆和每轮 DIB
    字节数，不强制 GC。

### cmd/opstool（真实宿主弹窗）

- `TestP28VisualMatrix90ScopeFilter`
  - **5 DPI（96/120/144/168/192）× 2 主题（浅/深）× 3 强调色（靛紫/蓝/绿）×
    3 宽度（窄 420 / 普通 500 / 宽 600 DIP）= 90 组**。每个 DPI/主题/强调色组合
    打开一个真实 `host.OpenOwnedModal` 实例（30 个宿主实例），记录实际 `Window.DPI()`
    与 `Snapshot()` 真实像素尺寸；校验标题栏、搜索/匹配标签、种类按钮、可视行、
    滚动列表裁剪和底部按钮的几何、最小间距、真实字体文本与真实像素对比度。
- `TestP28ScopeFilterModal500And600Visual`
  - 作用域弹窗 **500/600 DIP** 未选中/选中、真实鼠标行中心命中与半开右边界错失、
    原生搜索 `EDIT` 真实子窗内容/可见性/窗口区裁剪、滚动 30 行、详情列长文本像素
    守卫（选中/未选中、500/600 均验证；详情像素不得进入 schema 或勾选列），以及
    500×260 短窗。
- `TestP28APINetworkTLSVisual480And560`
  - 网络与 TLS 弹窗 **480/560 DIP**（高 760）真实宿主；真实鼠标切换 TLS 警告与
    重定向勾选，校验警告出现/收起时布局重排、两种勾选图形（Warning/WarningBg、
    Accent/CardSurface）的像素对比度与抗锯齿实色证据；切换 proxy 模式网络字段；
    原生证书/私钥/口令 `EDIT` 内容、可见性与窗口区裁剪；480/360 短窗滚出视口、
    滚回和窗口区裁剪后的真实 `EDIT`；192 DPI × 浅深 × 三强调色各一次真实布局、
    警告文本与两种勾选对比度复验。
- `TestP28LargeTextViewerPublicEntryVisual`
  - 只通过当前公开入口 `openLargeText` 打开合成内容，验证真实宿主 96/192 DPI、
    短窗 640×420 的快照渲染、真实原生查找 `EDIT` 内容/可见性与裁剪；不引用 P27
    私有布局字段。
- `TestP28ThirtyRoundRealHostHandles`
  - 真实 owned modal 打开→快照→关闭循环；先 24 轮预热，后 30 轮测量；记录 GDI/USER
    净增长、Go 堆、最近快照 RGBA 字节数和实际 DPI；不强制 GC，GDI/USER 净增长均
    要求 ≤ 0。

## 5. 独立复现与验收

```powershell
$tree = 'D:\Codes\DevOpsTool\.cache\winui-round-p26-p28\p28-visual'
$logDir = 'D:\Builds\WinUI\P26-P28-ffb7e66c\logs\P28'
$env:WINUI_VISUAL_REPORT_DIR = Join-Path $logDir 'artifacts'
Set-Location -LiteralPath $tree

# 框架 P28 夹具与失败证据
Push-Location framework\winui
try {
    go test -v -count=1 -run '^TestP28' ./uitest
} finally { Pop-Location }

# OpsTool 真实宿主矩阵、弹窗、查看器与 30 轮句柄
.\scripts\run-test-hidden.ps1 -run '^(TestP28|TestScopeFilterRestart|TestAPINetwork|TestP19|TestP25)'
```

完整验收按任务书的双架构定向、`scripts/test-winui.ps1`、`go vet ./...`、完整
`scripts/run-test-hidden.ps1` 和 `git diff --check` 顺序执行；日志和 HANDOFF 位于
`$logDir`，失败证据样例位于 `$logDir\artifacts`。这些路径不入库。

## 6. 限制与不覆盖

- DPI 是经真实宿主接收合成 `WM_DPICHANGED` 后的实际窗口 DPI 与真实缩放尺寸，不是
  多台物理显示器/多屏切换实验；不抓取用户桌面屏幕像素，只用 `host.Window.Snapshot()`
  和离屏 DIB 的真实渲染帧。
- 90 组矩阵的宽度三档是作用域弹窗 420/500/600 DIP、高度 460；API 480/560 在 96 DPI
  复验并在 192 DPI 对主题/强调色各扫一次，其余 DPI 的网络弹窗不构成 90 组之外的新
  承诺。
- 同环境基线只比较显式 `CompareRegions`；不提供跨机器字体/整图像素黄金基准。
  文本度量按运行机器的真实 GDI 字体计算。
- 高覆盖像素是用于 GDI AA/ClearType 的经验阈值，不替代人工视觉审查；它不读取
  设计令牌替代实际像素。`MinSolidPixels` 图形默认 1 个高覆盖像素、文本默认 4 个，
  用于证明实际笔画存在，不用于评价字形美观。
- 未在真实输入桌面手工操作 IME 候选窗、输入法组合、真实剪贴板、真实数据库/主机/
  凭据或真实本地文件；全部使用合成数据、隔离桌面、真实子窗口和临时目录。
  大文本查看器只验证当前公开入口，不绑定未来 P27 私有布局。
