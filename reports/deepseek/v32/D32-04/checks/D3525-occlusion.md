# D3525 · 部分遮挡时只对自有窗口取证 — PARTIAL(LOCAL)
两次追加尝试（脚本 `uia_occlusion.ps1`）：
1. 自有 fixture 置顶覆盖取样点（矩形 `[347,583,667,803]`、visible=True）→ FromPoint 仍返回产品 A；
2. 第二个产品实例置顶覆盖（`pid=63404`、矩形 `[347,583,1107,1103]`）→ FromPoint 仍返回 A（`pid=58796`）。
日志：D3525-occlusion-run.log、D3525-covered.log、D3525-uncovered.log、D3525-uncovered-again.log、D3525-second.log、D3525b-*.log。
判断：本桌面组合下 UIA `ElementFromPoint` 对同进程/无 provider 遮挡窗未按 z 序返回；遮挡口径需人工控制前台复核。
已证：FromPoint 命中时返回元素带 pid 与 RuntimeID，可用于判定归属（D3521/D3522/D3523/D3524）。
复跑：独占桌面用自有窗口精确覆盖目标点→FromPoint 不应返回被遮元素；解除遮挡后恢复命中。
