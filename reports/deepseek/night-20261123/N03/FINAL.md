# N03 · SQL 完整操作与宽表回归 · FINAL（D141–D170）

## 摘要

- 工作树：`D:\Codes\DevOpsTool\.cache\night-20261123\deepseek-ui`，分支 `night-20261123-deepseek`
- 起始：`night-20261123-N03-start` = `bd6fb18`（= N01-end）
- 结论：30 轮全部执行，PASS 30 / PARTIAL 0 / BLOCKED 0。SQL 完整工作流在 Demo 数据与既有测试夹具上验证通过；未发现视觉调整引入的状态、焦点或数据归属回归。真实外部库/IME 待实机。

## 30 轮要点（PASS）

工作流：对象树浏览独立 → 标签草稿/光标/滚动恢复 → 目标冻结与门禁 → F5/Ctrl+Enter/鼠标执行当前标签 → 运行/取消 → 迟到结果丢弃 → 状态矩阵（空/失败/超时/成功/取消）→ 10,000 行宽表 → 排序筛选分页同步 → 键盘行列/翻页 → NULL/长值/中文 → CSV 快照与顺序 → 详情开合 → 每标签隔离 → 窄窗可达 → 连接弹层子窗焦点 → 分栏边界。逐轮见 `PROGRESS.csv`。

关键证据：
- `shots/D148-canceling.png`（运行中：执行禁用/停止可用/底部“查询执行中”，保留上次结果）
- `shots/D150-empty.png`（0 行 · 22 ms，返回 0 行空态）
- `shots/D150-fail.png`（查询失败：只读拒绝写/权限不足，导出禁用）
- `shots/D151-bigresult.png`（10000 行 · 812 ms，12 列，NULL 显式，1/1667 页）
- `shots/D156-inspector.png`（结果详情抽屉）
- `shots/D158-narrow.png`（1000×720 紧凑）

## 测试命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./...` | 0 | 全 ok |
| `go test -run 'TestRunEventsKeepCancellation|TestCSVEscaping|TestWriteCSV|TestD26|TestD23Splitter|TestLayoutCompactThreshold|TestD54CompactLayout|TestV4ResultPagination|TestD29Snapshot'` | 0 | 全部 PASS（见 `PROGRESS.csv` D142/D149/D152/D155/D163） |
| `-smoke -render gdi` / `-paintprobe` / `-keyboardprobe` | 0 | PASS |

## 锚点（96 DPI 逻辑，1440×900）

会话条 40 / 矮工具行 32 / 侧栏 268 · 208 / 状态栏 28 / 行高 34 / 详情 320 / 圆角 6·8 —— 与 N01 一致，实测通过。

## 待实机 / 待裁决

- 真实外部 PostgreSQL 库、真实中文 IME、RDP：待实机（Demo/本地回环已验）。
- 结果原值复制经详情（v5 语义）延续，未改；如需单列按钮由 Codex 裁决。
- `night_capture.ps1`（`checks/`）为本包新增的截图辅助脚本（含可配置等待以捕捉 autorun 终态），仅本地证据用。
