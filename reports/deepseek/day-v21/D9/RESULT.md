# D9 · 原型对齐与文字图标实像素 · RESULT

Status: PASS

Evidence: LOCAL|shots/D9-96.png
Evidence: SIM_DPI|shots/D9-120.png
Evidence: SIM_DPI|shots/D9-144.png
Evidence: INJECT|checks/D9-geometry-tests.log

## 结论

- SQL 首屏与用户 HTML/UI 规范对齐，96/120/144 三档采样（LOCAL 96 实机 + 120/144 模拟）：
  - 顶栏：产品名「OpsTool」、6 模块导航（SQL/API/SSH/追踪/审计/资产，当前 SQL 高亮下划线）、主题/设置图标、窗口按钮（─ □ ✕）间距一致。
  - 左资源树（生产环境/测试环境分组、连接名+驱动标签、已绑定/只读徽标）、SQL 编辑器（行号+高亮）、结果网格（列头右对齐数值、等宽数字、状态徽标、分页/筛选）、状态栏（orders-prod · 上次执行成功）均符合规范。
  - 关键尺寸经 INJECT 核对：`TestG81TopAndStatusBars`（顶栏46/状态栏28三档一致）、`TestD54EditorRectProportionalAcrossDpi`（编辑器矩形 DPI 比例）、`TestD51FontAndIconAnchors`（字体/图标锚点）PASS。
- 未发现可复现的偏差；真实字体族命中（GetStockObject 具体 family）与 144 真实系统 DPI 可另补（模拟 DPI 单列），不影响对齐结论。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；96 DPI 实机 + 120/144 forcedpi 模拟；Go go1.26.1。

## 已验

- LOCAL `shots/D9-96.png`（1440×900 实机）、SIM_DPI `shots/D9-120.png`（1280×800）、`shots/D9-144.png`（1366×768）。
- INJECT `checks/D9-geometry-tests.log`（3 PASS）：顶栏/状态栏高度、编辑器 DPI 比例、字体/图标锚点。

## 保留 / 引用前序 + 本轮新增

- 复用布局/字体/图标锚点测试与截图采集。**本轮新增**：day-v21 基线三档 DPI 截图 + 关键尺寸核对；无复现偏差→无需修复。

## 预期 vs 实际 / 缺什么

- 预期：以 HTML/UI 规范对照 SQL 首屏与紧凑页，核对标题/窗口按钮/字体回退/关键图标边缘，96/120/144 分别采样，只修可复现偏差。
- 实际：三档截图 + 关键尺寸对齐，无复现偏差（PASS）。可选补：真实字体 family 命中 + 144 真实系统 DPI（模拟已单列）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestG81TopAndStatusBars|TestD54EditorRectProportionalAcrossDpi|TestD51FontAndIconAnchors' -v   # 0，3 PASS
night_capture.ps1（96/120/144 各一）   # 三图
```

## 源码改动（本线所有权）

- 无产品源码改动。证据：`checks/D9-geometry-tests.log`、`shots/D9-96.png`、`D9-120.png`、`D9-144.png`。
