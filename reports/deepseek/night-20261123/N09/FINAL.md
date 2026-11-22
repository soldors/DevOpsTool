# N09 · SQL 与公共外壳交付前验收 · FINAL（D231–D260）

## 摘要

- 工作树：`D:\Codes\DevOpsTool\.cache\night-20261123\deepseek-ui`，分支 `night-20261123-deepseek`
- 起始：`night-20261123-N09-start` = `7de66f2`（= N07-end）
- 结论：30 轮执行，PASS 29 / PARTIAL 1 / BLOCKED 0。跨包回归、状态矩阵、构建、探针、接口稳定性、删除控件去向、范围洁净均通过；Win7 候选（D243）因 build.ps1 -Win7 与 Win7 实机环境缺失记 PARTIAL。

## 五包起止引用索引（本地审查边界）

| 包 | start | end |
| --- | --- | --- |
| N01 | `night-20261123-N01-start` bcc994c | `night-20261123-N01-end` bd6fb18 |
| N03 | `night-20261123-N03-start` bd6fb18 | `night-20261123-N03-end` 06bd17c |
| N05 | `night-20261123-N05-start` 06bd17c | `night-20261123-N05-end` e5bc355 |
| N07 | `night-20261123-N07-start` e5bc355 | `night-20261123-N07-end` 7de66f2 |
| N09 | `night-20261123-N09-start` 7de66f2 | `night-20261123-N09-end`（本包 HEAD） |

## 150 轮状态对账

| 包 | 轮次 | PASS | PARTIAL | BLOCKED |
| --- | --- | --- | --- | --- |
| N01 | D111–D140 | 30 | 0 | 0 |
| N03 | D141–D170 | 30 | 0 | 0 |
| N05 | D171–D200 | 28 | 2（D194/D195 Win7） | 0 |
| N07 | D201–D230 | 29 | 1（D215 真实 IME） | 0 |
| N09 | D231–D260 | 29 | 1（D243 Win7 候选） | 0 |
| 合计 | 150 | 146 | 4 | 0 |

## 证据索引（Commit / 场景 / 命令 / 文件）

| 场景 | 命令 | 文件 |
| --- | --- | --- |
| SQL 首屏（生产/只读） | `-module sql -theme light -size 1440x900 -forcedpi 96` | `N09/shots/D233-sql-prod-light.png` |
| 紧凑 1000×720 | `-size 1000x720 -forcedpi 96` | `N09/shots/D234-sql-compact.png` |
| 深色 | `-theme dark` | `N09/shots/D235-sql-dark.png` |
| 宽表 10k | `-bigresult` | `N09/shots/D238-sql-bigresult.png` |
| DPI120（模拟） | `-size 1200x760 -forcedpi 120` | `N09/shots/D237-sql-dpi120.png`（实际 1500×950） |
| GDI/D2D 冒烟 | `-smoke -render gdi/d2d` | `N09/shots/D241-*-smoke.log` |
| 重绘/键盘探针 | `-paintprobe` / `-keyboardprobe` | `N09/shots/D244-*.log` |
| 构建哈希 | `GOARCH=amd64/386 go build` | `N09/shots/D242-build-hashes.log` |

## 测试命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0 | 通过 |
| `go test ./cmd/opstool/ -list Test` | 0 | 162 项在册（既有断言未删） |
| `-smoke -render gdi` / `-smoke -render d2d` | 0 | PASS |
| `-paintprobe` | 0 | PASS（句柄 104→103） |
| `-keyboardprobe` | 0 | PASS（6 模块） |
| `GOARCH=amd64/386 go build` | 0/0 | x64 sha256=7ECB8A9A…B75292，x86 sha256=46733AAD…B9BCE5 |

## 删除/收纳控件新入口（D250）

- 「格式化 / 更多」：已彻底删除（`paint_sql`/`interaction` 无 format/格式化/更多 残留，0 命中）。
- 运行→会话条「执行」按钮；换连接→矮工具行连接选择器（运行中锁定）；停止→工具行；导出/详情/筛选/分页/消息/历史/原值复制沿用。

## 待验 / PARTIAL / 待裁决

- **D243 PARTIAL（Win7）**：`C:\Program Files (x86)\Windows Kits\10\bin` 存在，但 `.\scripts\build.ps1 -Win7` 与 Win7 SP1 实机运行未在本会话执行。复现见 INTEGRATION。
- 待实机：真实 100%/125% DPI、RDP、跨屏、真实中文 IME、屏幕阅读器。
- **待 Codex 裁决**：① 顶栏 46 vs 参考 52；② 结果原值复制是否单列按钮（当前经详情/抽屉）；③ 全局无障碍（UIA/MSAA）公共外壳层接入。
- 范围洁净：全部改动在 `cmd/opstool/`（仅 1 个本线新增测试）+ `reports/deepseek/night-20261123/`；无构建产物入库、无越界。
