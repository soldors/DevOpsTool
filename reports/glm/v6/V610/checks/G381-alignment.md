# V610 · 检查记录汇总（G381/G385/G395/G405/G408）

## G381 · 五包界面变更与接线归属对齐

| 包 | 界面变更 | 共享接线 | 维护者 |
| --- | --- | --- | --- |
| V602 | API 草稿归属、参数模型/命中、URL 光标、保存门控 | api-pkey/pval/pdel/padd dispatch、pkey/pval 打字路由、Enter 进 URL、鼠标定位光标 | Codex |
| V604 | 无产品改动（回归主导） | ssh-sess-close Enter 白名单（建议） | Codex |
| V606 | 追踪详情面板、追踪/审计分页 | trace-row/trace-detail-close/翻页 dispatch、Esc、histrow addFocus | Codex |
| V608 | connDialogValidate/Summary | conn-save demo 分支调 validate + demo 资产 id 改 NewID | Codex |
| V610 | 无产品改动（终验） | — | — |

## G385 · 界面动作与数据归属矩阵

| 界面动作 | 数据归属 | 守卫 |
| --- | --- | --- |
| API 打字/退格/参数编辑 | apiState 编辑字段（选中 spec 或 orphanDraft） | 发送快照解耦（sendID/viewID） |
| API 保存 | 选中 spec（demo）/ apicfg store（live） | 受保护头/URL 用户信息拒绝 |
| SSH 连接/信任 | sshSession.gen + trust store | 指纹先行、变更阻断 |
| SFTP 浏览/下载 | browseOwner{uiID,generation} + 传输句柄 | 迟到丢弃、用户文件保护 |
| 追踪/审计详情 | paintedRows 帧快照 + 结构相等身份 | 元数据投影、上游脱敏 |
| 资产保存/打开 | assets store（live）/ 演示列表（demo） | assets.Validate、只读徽标 |
| 筛选/分页 | 各模块 state（page/lastCap） | 夹取、追加不串行 |

## G395 · 回环 vs 外部实机

- 回环（已验证）：D60/D31/D32/D62（API 发送/取消/截断/超时/受保护）、fxtest sshd（信任/指纹/多会话/SFTP 浏览/下载/取消全相位）、apicfg/assets/credentials 持久化。
- 外部实机（待验）：真实外部 SSH 主机、真实 PostgreSQL、授权桌面另存为、Win7 SP1 双架构实跑、真实 DPI/IME/读屏。

## G405 · Codex 合并优先顺序

1. V602：API 参数 dispatch 4 case + 打字路由 2 case + Enter 白名单 api-url（G285-wiring）。
2. V606：trace-row/trace-detail-close/翻页 dispatch + Esc + histrow addFocus（G345）。
3. V608：conn-save demo 分支调 connDialogValidate + demo 资产 id 改 NewID（G374）。
4. 共享结构字段 diff：apiState.orphanDraft、traceState 详情/分页 6 字段、auditState page/lastCap。
5. 复验顺序：每包 INTEGRATION 的「复验命令」段。

## G408 · 150 轮对账

| 包 | 起止引用 | 轮次 | 结果 |
| --- | --- | --- | --- |
| V602 | v6-V602-start → v6-V602-end | G261–G290 | 30 PASS |
| V604 | v6-V604-start → v6-V604-end | G291–G320 | 30 PASS |
| V606 | v6-V606-start → v6-V606-end | G321–G350 | 30 PASS |
| V608 | v6-V608-start → v6-V608-end | G351–G380 | 30 PASS |
| V610 | v6-V610-start → v6-V610-end | G381–G410 | 30 PASS |
| 合计 | 150 轮 | G261–G410 | 150 PASS + 0 PARTIAL + 0 BLOCKED（跨线接线项按契约移交） |
