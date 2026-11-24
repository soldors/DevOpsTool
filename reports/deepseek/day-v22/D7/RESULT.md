# D7 · 仅采集本应用窗口的 DPI 样本 · RESULT

Status: PASS

Evidence: LOCAL|shots/D7-96.png
Evidence: SIM_DPI|shots/D7-120.png
Evidence: SIM_DPI|shots/D7-144.png
Evidence: INJECT|checks/D7-shot-dims.txt

## 结论

- 用现有采集入口（`night_capture.ps1`，按启动的 OpsTool 测试进程窗口截图，**非桌面拼入**）在**本线离屏自有窗口**上生成同一 SQL 布局逻辑大小的浅色三档截图，尺寸与逻辑×DPI/96 完全一致（证明为客户区精确大小、无裁切/无桌面混入）：
  - 96 DPI：逻辑 1280×800 → **1280×800**（100%）。
  - 120 DPI（模拟）：逻辑 1100×700 → **1375×875**（1.25×）。
  - 144 DPI（模拟）：逻辑 1000×640 → **1500×960**（1.5×）。
- 采集限定本应用测试窗口（OPSTOOL 进程启动的窗口），仅含测试对象，无其它前台窗口拼入；大小与期望一致，未出现被裁切或大小不符的结果（若不符则不采用）。
- 真实字体族命中（GetStockObject 具体 family）与 144 真实系统 DPI 可另补；模拟 DPI 单列（SIM_DPI）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；96 实机 + 120/144 forcedpi 模拟；离屏自有窗口。

## 已验

- LOCAL `shots/D7-96.png`（1280×800）、SIM_DPI `shots/D7-120.png`（1375×875）、`shots/D7-144.png`（1500×960）。
- INJECT `checks/D7-shot-dims.txt`：三档实际像素=逻辑×DPI/96 精确匹配。

## 分层

- 本应用窗口采集（离屏、自有 PID、客户区精确）：PASS。
- 真实系统 DPI 前台（需独占桌面）：可补；本轮用 forcedpi 模拟单列。

## 保留 / 引用前序 + 本轮新增

- 复用 night_capture 采集。**本轮新增**：三档精确尺寸校验（拒绝裁切/大小不符），确认仅本应用窗口。

## 缺什么 / 补测

- 独占桌面 + 真实系统 DPI 切换 + 字体族命中采样（真实 DPI 单列，模拟已归档）。

## 命令与退出码

```
night_capture.ps1 -Exe dist/d7-x64.exe -Out shots/D7-96.png  -Module sql -Theme light -Size 1280x800 -Dpi 96
# 120: -Size 1100x700 -Dpi 120 ; 144: -Size 1000x640 -Dpi 144   # 均成功，尺寸=逻辑×DPI/96
```

## 源码改动（本线所有权）

- 无产品源码改动。证据：`shots/D7-96.png`、`D7-120.png`、`D7-144.png`、`checks/D7-shot-dims.txt`。
