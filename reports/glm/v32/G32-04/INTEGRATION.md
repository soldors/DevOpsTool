# G32-04 INTEGRATION · 集成说明

## 交付物

- `tasks/long-run-v32/drivers/glm/v32-local-clipboard-assets-theme.ps1`：三相 LOCAL 驱动
  （剪贴板读回 / 资产表单 / 深浅主题截图）。
- `reports/glm/v32/G32-04/checks/`：E1–E10 十组证据；`PROGRESS.csv` 50 行
  （48 PASS + 2 PARTIAL）。

## 与前包衔接

- start = v32-G32-03-end；G32-05 起 start = 本包 end（v32-G32-04-end）。
- 嵌入 PostgreSQL 只读回环（OPSTOOL_PG_LIVE=1）在 E5/E10 复用验证。
- 桌面独占性结论：外部应用弹窗即失效前台口径——后续包 LOCAL 轮次前置检查桌面。

## 机检

每五轮 `-RequireCheckpoint` 退出 0；最终 `G32-04: CHECKPOINT 50/50 PASS=48 PARTIAL=2`。
