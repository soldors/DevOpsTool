# D5 · 多编辑器会话标签溢出 · RESULT

Status: PASS

Evidence: INJECT|checks/D5-tabs-tests.log

## 结论

- 会话标签的**激活、Ctrl+Tab 环绕、前/中/后关闭的邻居回落、每编辑器草稿/光标锚点保留、会话数跟踪** 以 INJECT 实测 PASS：`activateSession`（鼠标激活 + `saveSessionView` 保留游标/视图）、`cycleTab`（前后环绕）、`removeQuerySession`（`activeAfterRemove` 邻居回落 + `releasePane` 释放）、活动标签溢出时回落当前会话。复用 `TestV903ActiveAfterRemove`。
- 真实 Scintilla 编辑器实例数随关闭递减与标签溢出视觉属前台项（本机无法构造真实 Pane，逻辑/会话映射已 INJECT 覆盖，见未验条件）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。合成会话夹具（`hwnd==0` 时不触真实 Scintilla）。

## 已验（INJECT，`checks/D5-tabs-tests.log`，5 PASS）

- `TestD5ActivateAndCycle`：`activateSession(2)`→active=2；`cycleTab(+1)` 2→3→0 环绕；`cycleTab(-1)` 0→3 环绕。
- `TestD5CloseNeighborFallback`：`activeAfterRemove` 前/后/当前中/最后 四类回落正确；实际 `removeQuerySession` 关前(非活动)/关当前中/关最后 后 active 与长度正确。
- `TestD5PerEditorDraftCaretPreserved`：三会话各不同草稿+光标，切换+关闭其它标签后各会话 text/cursor 完全保留。
- `TestD5SessionCountTracksPanes`：连续关闭到 1 个会话，active 回落 0，会话数一致（资源口径）。
- 复用 `TestV903ActiveAfterRemove`。

## 保留 / DevTools 适配（R05/R09）

- 参考 DevTools R05/R09。
- 本线落点：`native_windows.go activateSession/cycleTab`（激活+saveSessionView+cycleTab 环绕）、`interaction_windows.go removeQuerySession`（activeAfterRemove 回落+releasePane 释放）、`ui_v9_sql_session_windows.go activeAfterRemove`。逻辑符合预期，无丢会话/错回落缺陷。

## 预期 vs 实际

- 预期：鼠标 + Ctrl+Tab、活动标签溢出、前中后关闭、各编辑器草稿/光标锚点保留、多次关闭后资源、邻居回落。
- 实际：激活/环绕/四类关闭回落/草稿光标保留/会话计数 全部满足（INJECT）。

## 失败条件 / 缺什么

- 缺（前台视觉/资源实测）：加载 Scintilla 的前台会话，建多标签触发活动标签溢出，实测真实 Scintilla 实例数随关闭递减与标签溢出滚动视觉。

## 补测步骤

1. 前台建 8+ SQL 会话，触发活动标签溢出（横向滚动/省略）。
2. 鼠标点前/中/后标签、Ctrl+Tab 环绕；关闭前/中/后标签核对 neighbor 回落当前会话。
3. 每会话填不同草稿+光标锚点，切换/关闭后核对保留；统计 Scintilla 实例/句柄随关闭递减。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD5ActivateAndCycle|TestD5CloseNeighborFallback|TestD5PerEditorDraftCaretPreserved|TestD5SessionCountTracksPanes|TestV903ActiveAfterRemove' -v   # exit 0，5 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v16_sql_tabs_windows_test.go`（4 用例）。无产品源码改动、无共享改动。
