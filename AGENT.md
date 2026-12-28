# OpsTool Agent 开发指南

OpsTool 是面向 Windows 的运维桌面工具，使用 Go、GDI 自绘和 Scintilla。当前集成版支持 PostgreSQL 只读查询、受保护 API、SSH/SFTP 以及本地审计。v13 补齐持久化、文件覆盖和关窗回归，并复验原生 UIA、真库及双架构候选。 [v13 联合评审](tasks/long-run-v13/integration-review.md)

## 先读哪些文件

Windows 界面回归按 [自动化隔离约定](AGENTS.md#不打扰工作桌面) 执行。日常入口为 `.\scripts\run-test-hidden.ps1`。直接跑包测试和无人值守自检同样强制进入独立桌面。隔离失败时禁止退回工作桌面运行。

| 文件 | 用途 |
| --- | --- |
| [v34 三线后续开发](tasks/long-run-v34/README.md) | v33 联审后启用，每线新增 5 包 × 50 轮 |
| [v33 下一批三线长任务](tasks/long-run-v33/README.md) | 原队列联审后启用，每线新增 5 包 × 50 轮 |
| [v32 DeepSeek 长任务](tasks/long-run-v32/README-deepseek.md) | DeepSeek 5 包 × 50 轮，覆盖窗口、SQL、实验 UIA 和目标机补验 |
| [v32 GLM 长任务](tasks/long-run-v32/README.md) | GLM 5 包 × 50 轮，含 v31 证据复核、业务回归、关停与候选验收 |
| [v31 三线长任务](tasks/long-run-v31/README.md) | Core、DeepSeek、GLM 各 5 包 × 50 轮，含逐轮验收、证据收件和可复制提示词 |
| [night-v30 三线夜间队列](tasks/night-v30/README.md) | 两轮共 180 项，Core、GLM、DeepSeek 各 30 主 30 候补，静默交接 |
| [day-v29 GLM 长任务](tasks/day-v29/README.md) | 20 主 20 候补，非 SQL 操作、故障恢复、审计和目标机验收 |
| [day-v28 DeepSeek 长任务](tasks/day-v28/README.md) | 20 主 20 候补，SQL 完整操作、原生界面、UIA 与目标机验收 |
| [day-v27 Core 长任务](tasks/day-v27/README.md) | 5 主 5 候补，短行恢复、CSV 落盘、SQL 分词和时间筛选 |
| [day-v26 DeepSeek 长任务](tasks/day-v26/README.md) | 5 主 5 候补，SQL 结果交互、真库目录和 UIA 并发 |
| [day-v25 双线长任务](tasks/day-v25/README.md) | DeepSeek、GLM 各 5 主 5 候补，SQL 与 UIA、SFTP 与审计恢复 |
| [day-v24 DeepSeek 长任务](tasks/day-v24/README.md) | 5 主 5 候补，UIA 事件身份、SQL 查找和长草稿执行 |
| [day-v23 DeepSeek 长任务](tasks/day-v23/README.md) | 5 主 5 候补，SQL 布局、编辑器状态、UIA 与真实对话框 |
| [day-v22 长任务](tasks/day-v22/README.md) | DeepSeek、GLM 各 5 主 5 候补，UIA、编辑器、关窗与文件恢复 |
| [day-v21 长任务](tasks/day-v21/README.md) | DeepSeek 与 GLM 各 5 主 5 候补，原生事件投递与跨模块联调 |
| [day-v20 长任务](tasks/day-v20/README.md) | 三线各 5 主 5 候补，UIA、原生覆盖和核心数据 |
| [day-v19 白天队列](tasks/day-v19/README.md) | 两线各 5 主 5 候补，UIA 事件、原生对话框及进程收尾 |
| [day-v18 白天队列](tasks/day-v18/README.md) | 已交付，两线各 5 主 5 候补 |
| [night-v17 夜间任务](tasks/night-v17/README.md) | 两线各 5 主 5 候补，按独立交付件收件 |
| [night-v14–v17 联合评审](tasks/night-v17/integration-review.md) | 四夜收件、产品修复和候选实测 |
| [night-v16 夜间任务](tasks/night-v16/README.md) | 两线各 3 主 3 候补，补 SQL 历史详情及非 SQL 真实路径 |
| [night-v15 夜间任务](tasks/night-v15/README.md) | 两线各 3 个主任务、3 个候补，首项过检后连续执行 |
| [v14 夜间开发队列](tasks/night-v14/README.md) | 两线各 3 个主任务、3 个候补，续用 v14 工作树与收件 |
| [v14 联合评审](tasks/long-run-v14/integration-review.md) 与 [后续派发模板](tasks/night-v14/follow-up.md) | 实际收件结论、现行路由和首项交接 |
| [v14 八包长任务](tasks/long-run-v14/README.md) | DeepSeek 与 GLM 各 400 轮，含逐轮任务、总提示词和首五轮检查 |
| [v13 八包长任务](tasks/long-run-v13/README.md) | DeepSeek 与 GLM 各 400 轮，含逐轮任务、总提示词和五轮台账工具 |
| [v12 五包长任务](tasks/long-run-v12/README.md) | DeepSeek 与 GLM 各 250 轮，含逐轮任务、总提示词、实机矩阵和逐组证据核对 |
| [v11 五包长任务](tasks/long-run-v11/README.md) | DeepSeek 与 GLM 各 250 轮，含逐轮任务、总提示词和每五轮收件检查 |
| [v10 五包长任务](tasks/long-run-v10/README.md) | DeepSeek 与 GLM 各 250 轮，含逐轮任务、可复制提示词、文件所有权和逐包收件检查 |
| [v9 五包长任务](tasks/long-run-v9/README.md) | 每条线 250 轮，含任务单、总提示词和收件检查。见 [v9 联审](tasks/long-run-v9/integration-review.md) |
| [v8 五包长任务](tasks/long-run-v8/README.md) | 每线 150 轮，含任务单、总提示词、实机与收件检查。见 [v8 联审](tasks/long-run-v8/integration-review.md) |
| [v7 五包长任务](tasks/long-run-v7/README.md) | 每线 150 轮、两份总提示词和收件检查。见 [v7 联审](tasks/long-run-v7/integration-review.md) |
| [v6 五包长任务](tasks/long-run-v6/README.md) | 两线各 150 轮，以 SQL、原生交互和五模块业务闭环为重点 |
| [2026-11-23 夜间任务](tasks/night-20261123/README.md) | 每个 Agent 各 5 个 30 轮任务包、总提示词、夜间工作树和收件检查 |
| [v5 原型精简与派发](tasks/long-run-v5/README.md) | 以用户指定的 HTML 为页面基准，两条线各自执行删减和原生验收 |
| [第 81–110 轮任务](tasks/long-run-v4/README.md) | DeepSeek D81–D110、GLM G81–G110 已交付。见 [视觉联合评审](tasks/long-run-v4/integration-review.md) |
| [第 51–80 轮任务](tasks/long-run-v3/README.md) | 受保护 API、SSH/SFTP、服务与实机验收 |
| [第 21–50 轮任务](tasks/long-run-v2/README.md) | 上批 30 轮任务单与联合评审 |
| [首批双 agent 长任务](tasks/long-run/README.md) | 各 20 轮历史任务单、接口约定和联合评审 |
| [十轮交付里程碑](tasks/README.md) | 初始任务单、交付依赖与验收台账 |
| [交接入口](docs/README.md) | 原型预览方法和交付索引 |
| [开发文档](docs/development.md) | 版本范围、会话和执行契约、验收编号 |
| [界面规范](docs/UI_DESIGN_SPEC.md) | 桌面 UI 规范真源，工程门禁见 [AGENTS.md](AGENTS.md) |
| [HTML 原型](docs/opstool-prototype.html) | 浅色 SQL 两栏和其他模块的可点击演示 |
| [项目 README](README.md) | 现有 Demo、冒烟命令、x86/x64 和 Win7 构建 |

## 原生代码入口

| 位置 | 现有职责 |
| --- | --- |
| [cmd/opstool/main_windows.go](cmd/opstool/main_windows.go) | 启动参数、渲染入口及自检 |
| [cmd/opstool/native_windows.go](cmd/opstool/native_windows.go) | GDI 模式的窗口、控件、编辑器挂载和快捷键 |
| [cmd/opstool/chrome_windows.go](cmd/opstool/chrome_windows.go) | 自绘标题栏、控件、命中测试和弹窗 |
| [cmd/opstool/workbench_windows.go](cmd/opstool/workbench_windows.go) | 工作台的布局和绘制 |
| [internal/editor](internal/editor) 与 [internal/winruntime](internal/winruntime) | Scintilla 桥接和内嵌 DLL 加载 |

HTML 的查询和网络交互使用模拟数据。开发原生功能时，先用模拟适配器验证界面状态，再用真实测试库完成相应验收。Win7、Win10、Win11 共用默认 GDI 路径，新功能逐版验收。后台任务携带会话和执行 ID 回到 UI 线程更新，窗口销毁或会话换代时丢弃过期事件。

## DevTools 参考路径

参考目录为 `D:\Codes\DevTools\db_ops_studio_ui`，以下路径相对于该目录。旁边的 `db_ops_studio` 可用来对照旧实现。当前项目的交付范围、UI 和验收以本项目文档为准，参考目录缺席时也可以据此独立开发。

| 开发事项 | 参考源码 | 可借鉴的做法 |
| --- | --- | --- |
| B · 连接资产 | `internal/config/profile.go`、`internal/config/dsn.go`、`internal/config/secretstore.go` | 区分连接配置、DSN 生成与凭据存储。评审错误脱敏和配置默认值 |
| B · PostgreSQL 对象树 | `internal/modules/sql_query/postgres.go`、`internal/modules/sql_query/schema_paging.go` | 数据库与 schema 枚举、标识符引用、对象按需分页 |
| C · SQL 语句和执行生命周期 | `internal/modules/sql_query/script_exec.go`、`internal/modules/sql_query/query_timeout.go` | 引号与注释中的语句边界、上下文取消和超时、迟到结果处理。按本项目的单任务与只读契约实现 |
| D · 结果、导出与历史 | `internal/modules/sql_query/executor.go`、`internal/modules/sql_query/history.go`、`internal/exportio/exportio.go` | 记录列类型、限制预览行数、归属执行目标、临时文件写入及取消清理 |
| A · 主题 | `internal/ui/theme/palette.go`、`internal/ui/theme/size.go` | 统一维护颜色语义和尺寸数据。具体值取本项目界面规范 |

v7 各包的源码、函数和测试用例见 [DevTools 实现参考](tasks/long-run-v7/devtools-reference.md)。

参考项目使用 Gio 和 gvcode。OpsTool 的界面及编辑器继续沿用现有 GDI 和 Scintilla。采用参考代码前，核对许可证、依赖和 Windows 兼容性，并按本项目的接口及状态模型接入。应用构建和运行从本项目自身获取依赖与资源。

## 实现与验收

- SQL 页区分对象树浏览位置与标签执行目标。环境、实例、库和权限与执行入口相邻。查询开始时冻结目标，运行和取消期间锁定该标签的连接选择器。
- 只读权限由账号和数据库会话共同落实。结果、消息、光标与筛选在各标签独立保存。CSV 导出使用已有结果快照。
- 界面从 96 DPI 逻辑尺寸进行一次缩放。验证弹窗遮盖 Scintilla 子窗口、焦点回到发起控件、紧凑窗口仍可使用运行和停止入口。
- 涉及原生交互时，先执行 `go run ./cmd/opstool -smoke -render gdi`。构建入口为 `.\scripts\build.ps1`。Win7 包按项目 README 使用对应的 SDK 和 `-Win7` 参数。
- 第 51–80 轮的接线裁决、已验证范围和剩余实机项见 [联合评审](tasks/long-run-v3/integration-review.md)。API 按服务请求 ID 写审计，SSH 按会话代次处理后台输出，SFTP 分别按目录代次和传输 ID 更新。已有 SSH 主机继续从 `ssh_hosts.json` 加载。
- 本阶段按 [v5 文件所有权](tasks/long-run-v5/integration-contract.md) 开发，以 [用户指定 HTML 与 v5 验收](tasks/long-run-v5/acceptance.md) 核对结构、删减范围、真实截图、DPI 和定位锚点。
- 交接时注明完成的工作项与验收编号，以及实际测试的操作系统、架构、DPI 和渲染模式。分别记录编译、冒烟测试与实机结果。
