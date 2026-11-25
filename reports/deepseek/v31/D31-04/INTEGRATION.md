# D31-04 · INTEGRATION

## 接口与边界
- 公共窗口过程/输入分发/全局状态：Codex。本线仅 `ui_v11_a11y_*`/`ui_v20_a11y_*` provider 与结构/事件状态机、GDI 资源计数（`paint_probe.gdiObjectCount`）。
- Core：无依赖。GLM：无交互。

## 跨线最小复现/建议
- 实验 UIA 默认关闭为现行契约（`main_windows.go -uia-experimental` 默认 false）；改默认需架构裁决（D3280 记录），本线不擅改。
- 外部客户端/读屏/异DPI 缺项：需专用前台与目标环境；provider 侧已具备可复跑注入证据。

## 产物与交接
- 代码与证据留本地分支 `v31-deepseek`；end 标记 `v31-D31-04-end`。
- 下一包 D31-05 从本包 end 继续（候选与手测收口）。
