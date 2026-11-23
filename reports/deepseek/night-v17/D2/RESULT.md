# D2 · SQL 消息面板的错误恢复 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D2-msg-recovery-tests.log
Evidence: LOOPBACK|checks/D2-loopback-error.log

## 结论

- 执行终态与错误恢复以 INJECT 实测 PASS：成功/语法失败/断线失败/超时/取消 五类终态逐一——每 RunID 唯一终态、失败类保留旧结果（消息快照口径）、`runningSession` 归位（运行按钮可再用）、历史追加终态、错误消息不含敏感串；**取消后编辑草稿重跑可再次进入运行**（statusConnecting + runningSession=当前会话）。底层只读拒绝与合法只读以 LOOPBACK 实测 PASS。
- 真实前台点击「执行消息」页签、改草稿重跑的实拍需独占授权前台；本机共用桌面未取得独占，该前台路径 **PARTIAL**（终态逻辑/错误恢复/回环已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1；嵌入式 PostgreSQL 16 回环；合成 SQL（含 empty/fail/slow/timeout 触发词）。

## 已验（INJECT，`checks/D2-msg-recovery-tests.log`，4 PASS）

- `TestD2TerminalStates`：done/syntax(fail)/disconnect(fail)/timeout/cancel 五类——status 正确、runID 清空、runningSession=-1（按钮复位）、result 非 nil（失败保留/成功新快照）、错误消息经 `resultMessage` 呈现、历史首条终态匹配。
- `TestD2RerunAfterCancel`：取消终态后改文本 `runCurrent()` → runningSession=会话 id、status=statusConnecting（重跑进入运行态，不被取消卡住）。
- `TestD2ErrorMessageNoSecret`：错误消息含 `password authentication failed…` 但不含 `ro-pw-74/loopback-pw`（脱敏口径）。
- 复用 `TestRunEventsKeepCancellationAndIgnoreDuplicateTerminal`（取消保留 + 重复终态忽略）。

## 真实真库（LOOPBACK，`checks/D2-loopback-error.log`）

- `TestLiveLoopbackReadOnlySelect` PASS（6.94s）：只读角色合法 SELECT。
- `TestLiveLoopbackWriteDenied` PASS（6.98s）：DML 被拒（真实错误来源，错误归属该会话、不污染）。

## 保留 / DevTools 适配（R05）

- 参考 DevTools R05。
- 本线落点：`ops_windows.go onRunEvent`（终态按 sessionID+runID 归属、失败保旧结果消息快照、runningSession 复位、addHistoryFor 追加）、`paint_sql_windows.go paintMessages`（失败/超时/取消分行 + resultMessage）、`paint_shell_windows.go paintStatusBar`（任务/错误状态）、`runCurrent`（重跑）。只读权限保持（target.ReadOnly）。未发现需修缺陷。

## 预期 vs 实际

- 预期：语法错误/断线/超时/取消四类各触发；点消息改草稿重跑；终态原因、结果保留口径、状态栏与运行按钮一致。
- 实际：五类终态 + 重跑 + 脱敏 + 运行按钮复位 + 真库错误 全部成立（INJECT+LOOPBACK）；真实前台页签点击/重跑实拍待独占前台。

## 失败条件 / 缺什么

- 缺：**独占授权前台**，真实触发语法错误/断线/超时/取消，点「执行消息」页签查看终态、编辑草稿重跑、核对状态栏与运行按钮的实拍与 RunID。

## 补测步骤

1. 独占前台 `dist/opstool -live`（或 Demo），分别执行含语法错误/断线/超时/取消的合成 SQL（`fail`/`timeout`/手动停止）。
2. 点「执行消息」页签核对终态原因文本与脱敏；改草稿重跑，核对运行按钮复位→运行、状态栏一致、结果口径（失败保旧/成功替换）。
3. 记录每 RunID 首次终态。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD2TerminalStates|TestD2RerunAfterCancel|TestD2ErrorMessageNoSecret|TestRunEventsKeepCancellationAndIgnoreDuplicateTerminal' -v   # exit 0，4 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run 'TestLiveLoopbackWriteDenied|TestLiveLoopbackReadOnlySelect' -count=1 -v   # exit 0，2 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v17_sql_msgrecovery_windows_test.go`（3 用例）。无产品源码改动、无共享改动。
