# DeepSeek D21–D50 与字体图标补交预审

预审对象为 `e68271a3a2ff7b2b10c4587914c82e1b15cab141`，包含 `fdaf72b` 的 D21–D50 主交付及后续细节优化。隔离仓库工作树干净，最终差异均在约定目录内。本次是针对固定提交的独立复测。代码修复、接通能力和合并按约定等 GLM 结项后统一处理。

## 已复测

| 检查 | 实际结果 |
| --- | --- |
| `go test -count=1 -timeout=45s ./...` 和 `go vet ./...` | Windows 本机分别以 `amd64` 和 `386` 通过 |
| `go run ./cmd/opstool -smoke -render gdi -size 1024x768`、`-smoke -render d2d` | 均通过，分别完成 3,000 次 UI 回调 |
| `go run ./cmd/opstool -render gdi -paintprobe`、`-keyboardprobe` | 均通过。探针中 200 次空白处移动触发 0 次重绘，12 次缩放后 GDI 句柄无增长，6 个模块的焦点链标签均非空 |
| `OPS_DEBUG_FONTS=1` | 本机 GDI 读回 `Microsoft YaHei UI`、`Segoe UI`、`Consolas`；对照了 SQL 和 API 原生截图 |
| Win7 专用 Go SDK `build ./...` 与 GUI 包 | `amd64` 和 `386` 均编译，两个 GUI 包在本机通过 GDI 冒烟。目标 Win7 上的运行、输入与绘制待实机 |
| `go test -tags live -count=1 -timeout=45s -run '^TestLive' ./cmd/opstool ./internal/adapters/postgres` | 用隔离的回环 PostgreSQL 15，实际通过只读连接、中文对象名、执行、取消后重试、CSV、审计、宽表和写入拒绝。夹具已退出 |

## 合并前待修项

| 优先级 | 已见问题 | 联合验收门槛 |
| --- | --- | --- |
| P1 | 受保护认证当前只有界面提示。未配置凭据时，回环服务器仍收到实际请求 | 发出请求前按认证类型校验凭据引用和已解析字段。未配置状态在协议调用前返回。合并后验证未配置零出站、有效认证、脱敏与关闭取消。 [原生发送入口](../../.cache/long-run-v2/deepseek-ui/cmd/opstool/api_live_windows.go#L114) |
| P1 | API 页「新建集合」「新建请求」只显示提示，用户编辑的草稿没有保存入口。现有重启测试只覆盖初始化样例落盘 | 从原生动作创建集合和请求、修改、保存、关闭重开，验证真实记录和草稿保留。 [UI 动作](../../.cache/long-run-v2/deepseek-ui/cmd/opstool/interaction_windows.go#L492) |
| P1 | 请求响应只按发送编号判定，切换集合内请求时未切换响应归属。在 B 页面可显示 A 的迟到响应 | 响应归属同时绑定请求身份和发送任务，切换后显示所选请求对应的状态。 [请求切换](../../.cache/long-run-v2/deepseek-ui/cmd/opstool/api_ops_windows.go#L95) |
| P1 | `api.json` 损坏会让整个 `-live` 工作台启动失败，已有 SQL 功能一同不可用 | API 模块明确报告初始化失败，保留原文件。SQL、连接和历史仍能启动并运行。 [启动路径](../../.cache/long-run-v2/deepseek-ui/cmd/opstool/live_windows.go#L75) |
| P1 | 模拟下载进度回调读取当前标签，仅比较代次和文件名，并在 UI 线程写占位文件且忽略写入错误。切到另一标签会丢进度，同名同代次也可能归错标签 | 记住发起会话和传输 ID，目录换代独立。真实传输交由 GLM 服务写入、取消和清理；模拟界面显式标注模拟结果。 [下载路径](../../.cache/long-run-v2/deepseek-ui/cmd/opstool/ops_windows.go#L430) |
| P2 | 图标坐标缩放已生效，线段仍走默认细画笔，缩放描边只在边框应用。已有单测验证计算值，尚需校对实际像素 | 同源轮廓的线段与边框按最终尺寸统一笔宽，设置按钮把 28 点击区和图标尺寸分离。在 100%／125%／150% 实测。 [图标线段](../../.cache/long-run-v2/deepseek-ui/cmd/opstool/icons_windows.go#L51) |
| P2 | 历史重开时统一显示成 SQL，API 审计写入使用进程内发送编号。跨模块视图和去重仍需接服务身份 | 使用协议任务 ID 及模块归属。API、SSH、SFTP、SQL 各自从唯一写入方产生终态，在重开后保持分类。 [历史读取](../../.cache/long-run-v2/deepseek-ui/cmd/opstool/live_windows.go#L124) |

前四项使用独立 Go overlay 测试复现，测试文件在 `.cache/long-run-v2/codex-ui-preflight/`。使用 DeepSeek 隔离仓库为工作目录，运行 `go test -overlay ..\codex-ui-preflight\overlay.json -count=1 -run '^TestCodexPreflight' -v ./cmd/opstool`。测试预期是修复后才通过。

## PostgreSQL 联合验收阻塞项

在独立副本复测了 GLM 已提交的 G45 检查点 `f141ca8`。`go test -tags live -count=1 -run '^TestLivePing$' -v ./internal/adapters/postgres` 在回环 PostgreSQL 15 失败，日志为 `column r.rolreadonly does not exist`。同样的真实库测试在 DeepSeek 的集成底座通过。最终评审核对 GLM 的提交是否仍含该查询，保留 G45 中独立的只读加固，并以实际生效的会话设置及已有权限探测重测连接、对象浏览和运行。此项复测使用固定提交，GLM 工作树继续由 GLM 推进。

受保护 API、真实 SSH 和真实 SFTP 待联合接线。接入前以 [协作契约](integration-contract.md) 的凭据引用、TLS 校验、SSH 指纹确认、任务取消、资源释放、唯一审计写入和回环协议测试为准。中文 IME 组合、屏幕阅读器、真实 DPI、多屏与 RDP 单列实机验收。
