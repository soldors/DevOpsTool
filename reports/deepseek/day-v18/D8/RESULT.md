# D8 · SQL 历史详情的权限与异常记录 · RESULT

Status: PASS

Evidence: INJECT|checks/D8-history-meta-tests.log

## 结论

- 历史记录仅保留**允许的执行元数据**（time / title(会话名) / target(资产名) / module="SQL" / status / elapsed / rows / detail(错误摘要)），**不含 SQL 正文、结果值、凭据**——对 success/empty/cancel/fail 四类终态逐一核对通过；失败 `detail` 仅保存脱敏错误摘要（如 `permission denied for table secret`）。执行归属按 sessionID+runID（`lateEventBelongsTo` 守卫，旧 runID 不写历史）。独立于详情点击（本测试直接驱动 onRunEvent，不经 UI 点详情）。PASS。
- 未发现越权/泄漏缺陷，无需修复。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。合成会话/结果（含“敏感”SQL 文本用于验证不被记录）。

## 已验（INJECT，`checks/D8-history-meta-tests.log`，2 PASS）

- `TestD18HistoryMetadataOnlyNoSecret`：四类终态（success/empty/cancel/fail）历史首条 status/module 正确、success rows 匹配；标题=会话名、detail 错误摘要；均**不含** `supersecret123`/`SELECT * FROM secret`/`token=`（SQL 正文/凭据不落历史）。
- `TestD18HistoryFailAttribution`：当前 run=new 时，旧 run-old 失败事件不写历史（归属守卫）。

## 权限/异常差异（按状态）

- success：rows=结果行数；empty：rows=0（成功但空）；cancel：statusCanceled；fail：statusFailed + 脱敏错误 detail。各状态差异正确记录，归属到对应会话/runID。

## 保留 / 引用前序 + 本轮新增

- 承接 night-v16 D1 历史详情、night-v17 D2 终态。**本轮新增**：在 day-v18 合并基线上核对历史**仅元数据、无正文/凭据泄漏**、四类状态差异与归属守卫（独立于详情点击）。

## 预期 vs 实际

- 预期：可控回环生成空/取消/失败/成功记录，源数据处核对历史仅保留允许元数据与实际归属；独立于详情点击。
- 实际：四类元数据/差异/归属/无泄漏 全部成立（INJECT）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD18HistoryMetadataOnlyNoSecret|TestD18HistoryFailAttribution' -v   # exit 0，2 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v18_sql_historymeta_windows_test.go`（2 用例）。无产品源码改动、无共享改动。
