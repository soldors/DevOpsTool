# DeepSeek · v5 原型精简 最终报告（FINAL）

## 1. 工作树、基线与状态

- 工作树：`D:\Codes\DevOpsTool\.cache\long-run-v5\deepseek-ui`，分支 `v5-deepseek-ui`
- 任务基线 SHA：`276f5fe8f7667bbc2168fe43961996f193c0a2ee`（`v5-ui-baseline`；`263a27a` 为祖先，其 GDI Demo 即基线截图的样本）
- 最终代码 SHA：`9a84d7efe328ad3d3fe93fcf40ddd31edd357751`（v5 SQL 精简代码提交）；报告与截图提交 `ad5ae81ea7228d7cf3ef204629cb2deca819d5f3`
- 状态汇总：本线负责的 SQL 与公共外壳步骤全部完成；跨线页仅做公共外壳继承、不由本线修改。待实机项见第 6 节。

## 2. 删除与转移清单

| 项 | 处理 | 依据 |
| --- | --- | --- |
| 顶栏长模块标签（SQL 工作台/API 调试/…） | 改短标签「SQL/API/SSH/追踪/审计/资产」 | acceptance 顶栏行 |
| 底栏 `GDI 预览` | 删除 | 移除常驻 GDI 预览 |
| 底栏重复 `UTF-8` 编码 | 删除（编码在编辑器内，且光标已合并到工具带） | 移除重复编码 |
| 底栏硬编码 API 环境 / SSH 主机名（worker-staging-01 等） | 删除；非 SQL 模块不再臆造在线状态 | 移除硬编码环境/主机名 |
| SQL 大号脚本标题「订单状态核验」（20/26 pageTitle） | 删除（合并入会话标签+db-chip） | 去掉单独大标题 |
| SQL「执行目标」整行抬头 + 双行目标条（64） | 删除（目标合并入会话条 db-chip；`targetBarMinH=0`） | 去掉整行执行目标抬头 |
| SQL「SQL 编辑器」编辑器标题行 + 其内重复编码/光标 | 删除（编辑器仅剩 Scintilla + 边框；光标移至矮工具行单处） | 去掉重复编辑器标题 |
| 「格式化 / 更多」按钮及其命中 | 删除绘制与 `format` 动作（原仅弹「格式化（模拟）」） | 撤掉只弹模拟提示的入口 |
| 结果区独立「126 条记录 · 48 ms」统计行 | 合并到结果面板头（`N 行 · ms`，tab 行右侧，导出左） | 合并重复统计 |
| 结果「执行计划 / 耗时趋势 / 复制结果集」等 | 本轮不新增（原型演示项留在原型） | 本轮不加计划/耗时图 |

保留能力（新入口不变）：运行（会话条「执行」）、停止（矮工具行）、换连接（矮工具行连接选择器，运行中锁定）、消息/执行历史（结果 tabs）、筛选（结果工具行）、分页（结果页脚）、CSV 导出（结果面板头）、原值复制与详情（行详情/抽屉，随原语义）、分栏拖动、Scintilla 中文输入与焦点、目标冻结与只读语义。

## 3. 逐页锚点（96 DPI 逻辑，容差 ±2）

常规浅色 1440×900（逻辑=物理 1:1，Win11 内核 AMD64，Demo orders 126 行；命令 `-render gdi -module sql -theme light -size 1440x900 -forcedpi 96`；提交 9a84d7e）：

| 锚点 | 目标 | 实测 |
| --- | --- | --- |
| 顶栏高 | 52（规范）→ 本轮 46（基线已 46） | 46 ✔ |
| 会话条高 | 40 | 40 ✔ |
| 矮工具行高 | ~32（原型 editor-toolbar） | 32 ✔（`sqlToolStripHeight`） |
| 侧栏宽（常规/紧凑） | 268 / 208 | 268 / 208 ✔ |
| 状态栏高 | 28 | 28 ✔ |
| 结果表行高 | 34 | 34 ✔ |
| 详情抽屉宽 | 320 | 320 ✔ |
| 面板/控件圆角 | 8 / 6 | 8 / 6 ✔ |
| 面板间距（内容内边距） | 12 | 12 ✔ |

> 说明：规范固定锚点容差 ±2；顶栏沿用 v4 已定的 46（低于规范 52，用户此前明确要求降高，属已接受的偏差）。DPI 120/144 为 `-forcedpi` **模拟**（本机 150%），原始客户区因屏幕上限被裁到 1500×950 / 1500×1000（如实记录，不影响锚点核对）；真实 100/125% 系统缩放与 RDP 待实机。

## 4. 截图（同状态原型 / 改前 / 改后）

样本路径（`reports/deepseek/v5/shots/`）：

| 场景 | 改前（263a27a GDI Demo） | 改后（本轮） |
| --- | --- | --- |
| 常规浅色 SQL 1440×900 | `base-sql-light.png` | `after-sql-light.png` |
| 紧凑 SQL 1000×720 | `base-sql-compact.png` | `after-sql-compact.png` |
| 深色 SQL 1440×900 | `base-sql-dark.png` | `after-sql-dark.png` |
| DPI 120（模拟） | — | `after-sql-dpi120.png`（实际 1500×950） |
| DPI 144（模拟） | — | `after-sql-dpi144.png`（实际 1500×1000） |

原型对照：`tasks/long-run-v4/reference/deepseek_html_20261121_a12ad3.html` 的 `view-sql`（左对象浏览、右会话/执行条+矮工具行+编辑器+结果，面板头 `5 行 · 38 ms`）。

## 5. 命令、退出码与结果

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | 通过 |
| `go vet ./...` | 0 | 通过 |
| `go test ./...` | 0 | 全 ok（含 GLM `TestG81TableRowAndToolbarAnchors`：`toolbarHeight` 仍 48） |
| `go run ./cmd/opstool -smoke -render gdi` | 0 | PASS Win32 GDI |
| `go run ./cmd/opstool -smoke -render d2d` | 0 | PASS Direct2D |
| `go run ./cmd/opstool -render gdi -paintprobe` | 0 | RESULT=PASS（空白悬停 0 重绘；GDI 句柄无增长） |
| `go run ./cmd/opstool -render gdi -keyboardprobe` | 0 | RESULT=PASS（6 模块、0 空标签；格式化/更多 已离焦） |

真实 vs 模拟：本机（Win11 内核）amd64 实跑 GDI/D2D 冒烟与探针；DPI 96/120/144 为模拟；Win7 SP1/Win10/Win11 独立实机、RDP、跨屏、中文 IME、屏幕阅读器——**待实机**。

## 6. 未达项 / 待验 / 跨线

1. **真实多 DPI 与窄屏**：本机 150%，120/144 为模拟且受屏幕上限裁切；真实 100%/125%、RDP、跨屏待实机。
2. **Win7/Win10 独立实机**：仅本机 Win11 内核 kernel；需按镜像构建候选并实机跑冒烟。
3. **中文 IME 组合输入与屏幕阅读器**：需实机输入法/辅助技术。
4. **HTML 桌面灰底 + 白卡片阴影外框**：原生单窗 GDI 以浅底分层近似，不含桌面卡片投影（保留在参考图）。
5. **跨线**：未改动任何共享常量语义（`toolbarHeight`=48 保持）；SQL 使用自有 `sqlToolStripHeight`；未触碰 GLM 页面文件与其测试。语义/状态（只读、目标冻结、CSV、审计等）沿既有实现。
6. 结果区「原值复制」入口沿用既有行详情/抽屉（未新增独立按钮）；如合并时需单列按钮由 Codex 裁决。
