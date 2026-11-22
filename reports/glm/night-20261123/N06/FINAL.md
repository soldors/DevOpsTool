# N06 · G171–G200 最终报告（非 SQL 键盘与表单可达性）

## 环境与摘要

- Agent：GLM / ZCode（夜间线）；工作目录：`D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui`
- start：`night-20261123-N06-start`（= N04-end `789c514`）；**end：`night-20261123-N06-end`**（见 tags）
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**
- 摘要：五页焦点链清点并修复 4 处不可聚焦问题（SSH 主机行/会话标签、SFTP 四类命中、追踪行改 addFocus）；同名资产焦点标签去歧义（#序号）；认证/指纹弹层 Tab 域锁定复核；DPI 120 小窗焦点矩形最小尺寸验证；中文 IME 组合纯逻辑验证；探针六模块 0 空标签。

## 代码修复（本包产品改动，均为可达性）

| 文件 | 修复 |
| --- | --- |
| `paint_ssh_windows.go` | 主机行、会话标签 `hits.add`→`addFocus`；SFTP 上级/刷新/目录行/下载 `add`→`addFocus` |
| `paint_modules_impl_windows.go` | 追踪行 `hits.add`→`addFocus` |
| `ui_v5_modules_assets_windows.go` | 同名资产卡片标签 ` #N` 去歧义 |

审计历史行（paint_grid_windows.go，共享文件）仍为 add——归档为 Codex 最小改法（G199 #3）。

## 30 轮一览（详见 PROGRESS.csv，证据 SHA 77e01f3 + 终提交）

- G171–G175：焦点链清点（分页最低焦点数）、侧栏 Enter 通道、请求行行进顺序、发送/取消焦点切换、遍历轨迹（checks/G175-traversal.md）
- G176–G180：认证弹层 Tab 域锁定、认证切换重置编辑位（策略=清草稿）、详情键盘开合、禁用态标签、DPI120 小窗焦点矩形 ≥18×16lp
- G181–G185：SSH 焦点顺序（修复后主机→会话→工具→输入）、输入归属、表单取消策略（清空草稿）、指纹弹层域、SFTP 键盘可达（修复后全链可聚焦）
- G186–G190：追踪紧凑顺序（修复后行可聚焦）、审计空态返回、零/一/多行语义（零行无 UI 入口）、标签去歧义（修复）、键鼠路径（checks/G190-trace-audit-path.md）
- G191–G195：资产焦点一致性、滚动可达计划、连接弹窗独立 popupHits、测试入口+密码 • 遮蔽、创建/编辑语义复核
- G196–G200：深色令牌互异、中文 IME 组合、探针复跑（checks/G198-keyboardprobe.txt：六模块 13–27 区 0 空标签 ×2 主题）、共享接线归档（checks/G199-shared-wiring.md，6 项）、结项

## 测试命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go test ./cmd/opstool/` | 0 | 含 21 个 N06 回归 |
| `go test ./...` | 0 | 16 包 ok |
| `go vet ./...` | 0 | 干净 |
| `-keyboardprobe` / `-theme dark -keyboardprobe` | 0 | PASS/PASS（证据存 checks/） |

## 截图

shots/api-focus-baseline.png（1000×720）、assets-dedupe.png（深色 125% 模拟 DPI）。

## 待验与影响

| 项 | 状态 | 影响 |
| --- | --- | --- |
| 审计行键盘聚焦 | Codex（G199 #3，1 行改动） | 审计行暂不可 Tab；鼠标路径正常 |
| api-reqtab Enter 白名单 | Codex（G199 #4，1 行改动） | 子标签 Enter 暂无效 |
| 资产行点击/wheel | Codex（G199 #1/#2，承接 N02） | 维持 |
| 屏幕阅读器实测 | 待实机 | 焦点链标签唯一/非空已固化 |
