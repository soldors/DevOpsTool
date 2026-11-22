# 第 81–110 轮视觉联合评审

评审日期为 2026-11-22。共同任务基线为 `24d1caf`，应用基线为 v3 的 `4c6dd4f`。两条路线的源代码按所有权纳入 `v4-codex-integration`。 [视觉基准](visual-acceptance.md) · [设计图](../../docs/opstool-prototype.html) · [OpsMaster 原始参考](reference/deepseek_html_20261121_a12ad3.html)

| 路线和源提交 | 联审结论 |
| --- | --- |
| DeepSeek `7b13894` | 纳入浅深表格分隔、对象树选中竖线和顶栏调整。字号、列宽和结果翻页由 Codex 补齐。 [交付](../../reports/deepseek/v4/FINAL.md) |
| GLM `c76a1e5` | 纳入模块度量、API 请求和响应布局、侧栏及状态呈现，以及模块回归测试。GLM 构建产物和越界源码改动留在隔离分支，最终候选从集成源码重新构建。 [交付](../../reports/glm/v4/FINAL.md) |

## 本轮修复

- SQL 结果列按表头与有界样本测量，剩余宽度分给文字列。订单号、时间和数值使用 12 逻辑像素的等宽字体。常规样本中订单编号和秒级时间可完整显示。宽表仍可横向滚动。
- 按可见行数分页，页脚、翻页和选中行键盘导航使用同一容量。修正排序或筛选后 NULL 显示与复制原值应使用的源行索引。紧凑窗页脚显示实际行范围。
- Scintilla 将逻辑字号转换为设备 DPI 下的分数点大小。强制 DPI 截图时，编辑器与外壳按相同目标缩放，避免本机 150% 使模拟 100% 的编辑器文字偏大。
- API 侧栏支持输入、退格、集合筛选、滚轮、键盘与鼠标折叠。GLM 的折叠状态改为按窗口及集合 ID 保存。请求详情展示现有环境、认证摘要和响应计时，紧凑窗中保留发送入口。通用模块标题隐藏尚无对应详情视图的按钮，资产行详情入口继续可用。
- 沿用自绘窗口边界和规范表头大小写。OpsMaster 图中的桌面背景、浮层阴影和卡片外框保留为设计差异。

## 原生截图

Windows 11 上以同一客户区、主题、模拟 DPI 和 Demo 数据截图。常规样本均为 1440×900 物理像素、模拟 96 DPI；仅包含 OpsTool 客户区。执行入口为 [截图脚本](../../reports/codex/v4/capture.ps1)。

| 模块 | v3 基线 | 本轮集成 |
| --- | --- | --- |
| SQL | [改前](../../reports/codex/v4/shots/before-sql.png) | [改后](../../reports/codex/v4/shots/after-sql.png) · [1000×720](../../reports/codex/v4/shots/after-sql-compact.png) |
| API | [改前](../../reports/codex/v4/shots/before-api.png) | [改后](../../reports/codex/v4/shots/after-api.png) · [详情](../../reports/codex/v4/shots/after-api-details.png) · [认证弹窗](../../reports/codex/v4/shots/after-api-auth.png) · [紧凑深色](../../reports/codex/v4/shots/after-api-dark-compact.png) |
| SSH | [改前](../../reports/codex/v4/shots/before-ssh.png) | [改后](../../reports/codex/v4/shots/after-ssh.png) · [SFTP](../../reports/codex/v4/shots/after-ssh-sftp.png) |
| SQL 追踪 | [改前](../../reports/codex/v4/shots/before-trace.png) | [改后](../../reports/codex/v4/shots/after-trace.png) |
| 审计 | [改前](../../reports/codex/v4/shots/before-audit.png) | [改后](../../reports/codex/v4/shots/after-audit.png) |
| 资产 | [改前](../../reports/codex/v4/shots/before-assets.png) | [改后](../../reports/codex/v4/shots/after-assets.png) |

SQL 已补录 [模拟 120 DPI](../../reports/codex/v4/shots/after-sql-dpi120.png) 和 [模拟 144 DPI](../../reports/codex/v4/shots/after-sql-dpi144.png)。DeepSeek 原始全桌面截图留在其隔离工作树。

## 验收与候选包

- Windows `amd64` 和 `386` 全量测试通过。默认和 `live` 标签的 `go vet` 通过。
- 标准构建和 Win7 SDK 构建分别产出 x64/x86。四个 EXE 均在 Windows 11 运行 GDI 冒烟。源码 Direct2D 冒烟、重绘探针、六模块键盘探针通过。
- 候选在 `dist/long-run-v4/`，Win7 版本在其中的 `win7/`，哈希见 `SHA256SUMS.txt`。
- Win7 SP1 和 Win10 实机、实际 100%／125% 系统缩放、RDP、跨屏、中文 IME 和屏幕阅读器尚待目标环境验收。

## 顶栏同步与修复

从 DeepSeek 提交 `fbe1d2a` 同步 46 逻辑像素高的紧凑顶栏和 18 逻辑像素的导航图标。沿用同步稿腾出导航空间的安排。右侧的太阳或月亮按钮切换主题，齿轮打开主题设置菜单。模块图标的闭合轮廓改为连续描边，图标和窗口按钮随 DPI 缩放，几何边缘处于各自的绘制框内。

在 Windows 11 录制原生客户区，另以 GDI 像素测试校验 96、120、144、192 DPI 下的文件夹轮廓与控件边界。 [常规顶栏](../../reports/codex/v4/topbar/light-96.png) · [150% 模拟紧凑顶栏](../../reports/codex/v4/topbar/compact-144.png) · [125% 模拟深色顶栏](../../reports/codex/v4/topbar/dark-120.png)

顶栏图标修复的候选包在 `dist/long-run-v4-topbar/`。

## 窗口交互与启动位置

品牌区和顶栏空白处交给 Windows 标题栏命中测试。导航、主题、设置及三个窗口按钮继续使用绘制时的同一组可点击矩形。双击切换最大化及还原，启动尺寸按前台显示器的工作区限制后居中。

在 Windows 11 用实际鼠标输入通过最大化、还原和拖动验证。默认启动窗口在 2560×1528 工作区内的起点为 (430, 264)，尺寸为 1700×1000，四周留白对称。本次候选包位于 `dist/long-run-v4-window/`，Win7 候选位于其中的 `win7/`。

## 图标与字体抗锯齿

拖动和居中版本作为对照。GDI 外壳请求 ClearType，Scintilla 启用 LCD 优化并修正首个可见行的读取消息。顶栏、对象树、搜索、执行和结果区等常用图标按每轴 4 倍采样轮廓，使用 GDI AlphaBlend 合成边缘。缓存按图形、实际像素尺寸和前景色索引，DPI 变化及窗口关闭时释放。 [微软 AlphaBlend 像素格式](https://learn.microsoft.com/en-us/windows/desktop/api/Wingdi/ns-wingdi-blendfunction)

Windows 11 原生窗口模拟 100%／125%／150% DPI。125% 同尺寸样本中，顶栏主题和设置图标从单一前景色变为带有 15 级过渡色的边缘。探针实测 200 次空白悬停触发 0 次重绘，缩放和最小化恢复后 GDI 句柄从 110 到 109。双架构全量测试、六模块键盘探针、GDI 和 Direct2D 冒烟通过。 [125% 改前](../../reports/codex/v4/smoothing/before-120.png) · [125% 改后](../../reports/codex/v4/smoothing/after-120.png) · [125% 深色](../../reports/codex/v4/smoothing/after-dark-120.png)

标准包和 Win7 候选均为 x64/x86，放在 `dist/long-run-v4-smoothing/`。四个 EXE 已在 Windows 11 运行 GDI 冒烟。Win7 SP1、Win10 和目标屏幕的实际 DPI 待实机验收。
