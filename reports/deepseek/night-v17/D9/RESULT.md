# D9 · 跨模块返回 SQL 的焦点与编辑连续性 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D9-module-return-tests.log

## 结论

- 跨模块返回 SQL 的编辑连续性以 INJECT 实测 PASS：SQL→API→SQL 往返中会话**草稿/光标/选区/分页完全保持**、模块状态正确、返回后活动 SQL 会话不变；离开 SQL 时清理临时交互态（查找结束、连接下拉清空、`focusAfterPaint` 复位，不携带旧焦点复活）；返回后鼠标激活不同会话各自草稿独立保留。
- 真实前台用键盘（快捷键/焦点环）与鼠标分别返回 SQL、比较编辑位置/键盘可达区/不恢复旧焦点情形的实拍需独占授权前台；本机共用桌面未取得独占，该前台视觉/焦点路径 **PARTIAL**（状态连续性已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。纯 UI 模型（hwnd==0，不触真实 Scintilla）。

## 已验（INJECT，`checks/D9-module-return-tests.log`，3 PASS）

- `TestD9ModuleRoundTripKeepsEditor`：SQL→API→SQL，`text/cursor/view.selected/page` 全保持，`focusAfterPaint` 离开清空，返回后 currentSession 不变。
- `TestD9LeaveClearsTransientFocus`：离开 SQL 时 `find` 关闭、`connPicker` 清空、`focusAfterPaint` 复位（不复活旧焦点）。
- `TestD9ReturnActivateKeepsPerSessionDraft`：返回后鼠标 `activateSession` 切换两会话，各自草稿/光标独立保留。

## 保留 / DevTools 适配（R05/R07）

- 参考 DevTools R05/R07。落点：`interaction_windows.go switchModule`（离开清临时态/隐藏非活动 pane、返回 Show 当前会话+relayout）、`saveSessionView`（读回 pane 文本/光标/首行到会话）、`activateSession`（切会话保存+显示）。行为符合预期，未发现丢编辑/复活旧焦点缺陷。

## 预期 vs 实际

- 预期：从已确认光标 SQL 编辑器切到 API/资产，键盘与鼠标分别切回，比较编辑位置/键盘可达/不恢复旧焦点。
- 实际：编辑状态连续性 + 临时态清理 + 多会话草稿 全部成立（INJECT）；真实前台键盘/鼠标返回的焦点环与选区视觉待独占前台。

## 失败条件 / 缺什么

- 缺：**独占授权前台**，从已放置光标的 SQL 编辑器切 API/资产，再用键盘与鼠标分别返回，记录模块/焦点/Scintilla 选区轨迹与“不恢复旧焦点”情形。

## 补测步骤

1. 独占前台在 SQL 编辑器放置光标（记录 Selection/FirstVisibleLine），切 API→资产→SQL（键盘切换一次、鼠标切一次）。
2. 核对返回后光标/选区/首行一致、键盘可达区正确；关闭另开情形下不复活旧焦点。
3. 记录离开/返回时的 module、焦点、Scintilla 选区。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD9ModuleRoundTripKeepsEditor|TestD9LeaveClearsTransientFocus|TestD9ReturnActivateKeepsPerSessionDraft' -v   # exit 0，3 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v17_sql_modulereturn_windows_test.go`（3 用例）。无产品源码改动、无共享改动。
