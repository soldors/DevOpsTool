# D32-04 · 实验 UIA、外部客户端与窗口资源 · FINAL

轮次 D3501–D3550 · start `v32-D32-04-start` = `c2417c97`（D32-03 end）。

## 状态（50/50：39 PASS / 11 PARTIAL / 0 BLOCKED）
- 外部客户端阳性对照 D3501–D3505：全 PASS（MTA COM 注册/同线程 Remove、参考窗口结构事件非零 + RuntimeID、arch/PID/HWND、
  错误 PID 负面对照 exit=4、x64/x86 双架构）。
- 产品原生 UIA 路径 D3506–D3510：全 PASS（默认关闭 + GDI 可用、外部枚举根与 10 子节点、RuntimeID 登记、
  ChildRemoved 身份、Invoke Run/Stop 终态）。
- 属性与状态通知 D3511–D3515：全 PASS（enabled/name 计划带前后值、结构片段、同视图零计划、UIA 焦点与自绘焦点一致）。
- 实例与关闭 D3516–D3520：全 PASS（双实例真实隔离【两 fixture，接收器只收绑定 PID】、关 A 保 B、外部持有关闭、
  重启新身份、并发关闭回基线）。
- 坐标/FromPoint/遮挡 D3521–D3525：D3521/D3524 PASS（bounds 与窗口逐值一致、恢复后 RT 不变）；
  **D3522/D3523/D3525 PARTIAL**（桌面被控制台窗口占用，FromPoint 返回他进程元素；已给独占桌面复跑步骤）。
- 事件边界与敏感信息 D3526–D3530：**D3526 PARTIAL**（本侧 provider 视图/计划无草稿凭据，但内嵌 Scintilla 原生子窗 Pane 名暴露正文，跨线交 Codex）；
  D3527–D3530 PASS（禁用 Invoke、生产只读最小、瞬时启停合并、关闭不串实例）。
- 读屏与真实焦点 D3531–D3535：**D3531–D3534 PARTIAL**（Narrator/Inspect/焦点顺序/异 DPI 读屏缺设备）；D3535 PASS（替代证据链）。
- GDI 与耐久资源 D3536–D3540：全 PASS（进程内正计数 104→103、滚动/主题/关闭峰值有界、provider 归零、三结论分级；
  进程外 GetGuiResources=0 记工具缺项）。
- 回退与跨架构 D3541–D3545：全 PASS（GDI 回退、x86 BOOL/结构片段、x64 语义一致、超时仅清本实例、R07 对照）。
- 包验收 D3546–D3550：全 PASS（日志串联、v31 D3255/D3261 复盘、三层来源、50 轮与资源闭环、包报告）。

## 新增工具（可复跑）
- `tasks/long-run-v32/drivers/deepseek/uia_receiver.cpp`：外部 MTA 接收器，含 `--dump-tree <pid>`、`--from-point <pid> <x> <y>`；
  x64/x86 均构建通过（VS2022 `/utf-8`）。
- `tasks/long-run-v32/drivers/deepseek/uia_fixture.cpp`：可控参考窗口（结构/属性事件源）。
- `tasks/long-run-v32/drivers/deepseek/uia_coords_probe.ps1`、`gdi_probe.ps1`：坐标与 GDI 采样（不注入输入）。

## 交 Codex 的发现（跨线，需主窗口结构/原生子窗托管）
- D3526：外部 `--dump-tree` 显示 **ct=50033(Pane)** 节点名称即 SQL 草稿全文——该节点来自内嵌 Scintilla 原生子窗的窗口文本
  （WM_GETTEXT 返回文档内容），非本线 provider 视图。建议：以包裹层窗口承载编辑器并暴露稳定名称，或拦截 legacy IAccessible 桥；
  见 `checks/D3526-finding-draft-leak.md`、`checks/D3526-privacy.md`。

## 门禁
- `TestV32` 126/126 pass；x64/386 `go build ./...`=0；`go vet ./...`=0。

## 实机缺项（11 项 PARTIAL）
- 独占桌面：FromPoint/最小化/遮挡（D3522/D3523/D3525）、Narrator/Inspect/焦点顺序（D3531–D3533）。
- 目标机：异 DPI 读屏（D3534）。
- 跨线：原生 Scintilla 子窗名称暴露草稿（D3526）。

## 交接
- 下一包 D32-05（D3551–D3600，Win7/Win10 候选、跨屏与整线终验）start = 本包 end。
