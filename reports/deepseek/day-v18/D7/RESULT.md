# D7 · 查询失败后仍可用的工作区 · RESULT

Status: PASS

Evidence: INJECT|checks/D7-fail-workspace-tests.log
Evidence: LOOPBACK|checks/D7-loopback-fail.log

## 结论

- 承接 night-v17 D2 的回环失败→恢复流程，验证"失败后工作区仍可用"：失败终态后 **run 按钮复位**（`runningSession=-1`）、**草稿(s.text)保留**、失败消息可读；**低可用尺寸(紧凑布局)**下工具栏/结果区/状态栏几何非塌陷；**编辑草稿后重跑重新进入运行态**。承接真实错误源 LOOPBACK `TestLiveLoopbackWriteDenied` PASS。
- 未在本轮复现新缺陷（night-v17 已有结论一致，本轮在 day-v18 合并基线上复验通过）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环；合成 SQL。

## 已验（INJECT，`checks/D7-fail-workspace-tests.log`，3 PASS）

- `TestD18FailLeavesUsableWorkspace`：失败终态→runningSession=-1、`s.text` 原草稿保留、`resultMessage` 非空、status=failed；改草稿 `runCurrent()` → runningSession=会话、status=connecting（重跑可用）。
- `TestD18FailCompactLayoutValid`：紧凑 1000×720 下 toolbar/results/statusBar 矩形非空（不塌陷）；失败消息快照可读。
- 复用 `TestD2RerunAfterCancel`（取消后重跑）。

## 真实真库（LOOPBACK，`checks/D7-loopback-fail.log`）

`TestLiveLoopbackWriteDenied` PASS（6.75s）：只读角色 DML 被拒（真实错误来源），不污染会话。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v17 D2 的失败恢复语义。**本轮新增**：在 day-v18 合并基线上聚焦"失败后工作区仍可用"（草稿保留/按钮复位/紧凑几何）+ 真库写拒绝复验。

## 预期 vs 实际

- 预期：挑一个回环失败到恢复的用户流程，低可用尺寸检查消息/工具栏/当前草稿；只修新复现问题。
- 实际：失败后草稿保留、按钮复位、紧凑几何有效、重跑可用（INJECT）+ 真库失败源（LOOPBACK）；**本轮未复现新缺陷，无需修复**。真实前台视觉可补。

## 补测（可选前台视觉）

- 独占前台触发回环失败，缩到 1000×720 截图消息/工具栏/草稿，重跑恢复。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD18FailLeavesUsableWorkspace|TestD18FailCompactLayoutValid|TestD2RerunAfterCancel' -v   # exit 0，3 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackWriteDenied -count=1 -v            # exit 0，PASS(6.75s)
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v18_sql_failworkspace_windows_test.go`（2 用例）。无产品源码改动、无共享改动。
