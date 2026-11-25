# v34 执行与联审约定

## 启用和分工

- 以 [v33](../long-run-v33/README.md) 整线收件和 Codex 联审为前置。首包 start 指向 `v34-<线路>-baseline`，后包 start 指向同线前包 end。候选取自实际完成后审定的产品提交。
- Core 管数据服务与 PostgreSQL。DeepSeek 管原生 SQL UI、Scintilla、窗口与实验 UIA。GLM 管 API、SSH/SFTP、审计、追踪、资产与凭据。窗口公共过程、共享输入、全局状态、依赖和构建公共入口由 Codex 处理。精确范围见 [ownership.json](ownership.json)。
- SQL 沿用现有只读策略。预览生成可查看、复制或插入的文本，执行仍需明确操作。API 响应比较限定同请求同环境。SFTP 重试使用新的传输身份并保留信任和覆盖检查。继续使用凭据引用与脱敏。
- 样式遵循 [界面规范](../../docs/ui-design-spec.md) 和 [用户原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)。沿用默认 GDI 与实验 UIA 的默认关闭状态。DevTools 参考文件和采用理由写入各包 FINAL。

## Core 与 SQL UI 对接

| Core 交付 | SQL UI 消费 | 先行工作 |
| --- | --- | --- |
| C34-01 对象及列元数据、限定名、预览文本 | D34-01 对象详情、复制和插入预览 | 复用现有目录入口做布局、错误态和能力不可用场景 |
| C34-02 执行阶段、终态关联及脱敏诊断 | D34-02 SQL 状态和用户恢复入口 | 先用已存在的 RunID 与运行状态完成界面 |
| C34-03/04 结果概览、快照和导出准备信息 | D34-03 结果概要、当前范围及导出进度 | 先用当前结果快照验证已有交互，后接审定口径 |

同一功能的生产者和消费者验收分别记录。跨线 API 等待 Codex 审定，先完成能使用正式现有接口的工作。模型证据注明实际覆盖。GLM 在独立接口范围内并行。

## 每五轮的交付

- 先提交五轮实际证据，再提交追加五行的 `PROGRESS.csv`。列为 `Round,Status,Commit,Layer,Evidence,Test,Observation`。五行引用同一固定证据 SHA。使用正常入口和独立断言，修复记录保留前后对照。
- Go 测试使用 `go test -json -count=1` 的实际 run/pass 和精确名字。证据层级为 SOURCE、BUILD、INJECT、LOOPBACK、SIM_DPI、LOCAL、TARGET。任务注明 LOCAL 或 TARGET 时按真实环境给 PASS。缺项记录 PARTIAL、已验范围和复跑步骤后继续。
- 回环只连接本次授权夹具。数据用合成样本和独立目录。真实窗口取证仅限独占可操作桌面及自有 PID、HWND、owner 和标题。桌面失配时停止前台动作。
- 每五轮过检查点。每包恰好 50 条，提交 FINAL.md 与 INTEGRATION.md，再建 end 并过包机检。会话到边界写 RESUME，记录最新两个检查点、下一轮和复跑入口。末包 end 前提交整线 FINAL。
- 整线执行实际全量测试、vet、双架构构建、适用回环和探针。候选记录产品提交、PE 架构、完整 SHA256、工具链、实际冒烟和目标机缺项。Codex 联审及本地合并，用户手工分发。
