# G5 · 下载取消审计与重开 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G5-driver.log
Evidence: LOCAL|checks/G5-history.jsonl

## 真实层（真机 + 回环，显式对话框驱动）

- **succeeded**：阶段 1（stall 前）显式驱动原生对话框（WM_SETTEXT 目标 + BM_CLICK 保存）→ 真实下载完成 → 审计 `sftp-download/succeeded`（refId=xfers-73981667）。
- **canceled**：阶段 2（stall-on）下载挂起（进度条 0%）→ 抽屉取消按钮 → 传输取消 → 审计 `sftp-download/canceled`（refId=xfers-7e47f5cc）。
- **重开**：WM_CLOSE 优雅退出 → audit 模块重开 → 检索（07-audit-searched.png）；history.jsonl 三行（succeeded/canceled/ssh-session closed）与传输 ID 逐条对照，无旧目标覆盖。
- 系统剪贴板未使用（未获单独授权）。

## 命令与退出码

`pwsh -NoProfile -File G5-driver-script.ps1 ...` → exit 0。
