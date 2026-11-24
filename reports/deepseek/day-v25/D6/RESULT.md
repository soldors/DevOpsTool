# D6 · 微软拼音在多标签的组合与候选锚点 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D6-ime-find.log

## 结论

- **注入层**（复用既有 IME/查找用例，9 PASS）：IME 组合更新/提交/取消、连续更新单次提交、提交一次不重复、失焦/取消不提交；查找中文 UTF-8 边界、文档刷新、状态。多标签会话归属：`find.pane`/`sessionID`/`document` 绑定当前编辑器，切标签后查找状态归属对应会话（D2 已验 `findHighlightPane` 按 pane+选区+文档匹配）。
- **真实微软拼音前台（候选窗锚点位置、组合提交一次、Esc 取消、切标签）需独占授权前台 + 真实输入法**；本会话桌面共用 → 真实输入实链 **PARTIAL**（注入 + 查找状态/会话隔离已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；已装微软拼音；桌面共用、无独占前台。

## 已验（INJECT，`checks/D6-ime-find.log`，9 PASS）

- `TestD20ImeCommitOnceNoDup`/`BlurCancelNoCommit`/`SequentialUpdatesSingleCommit`、`TestD52ImeComposeUpdate/Commit/Cancel`、`TestV705FindMatchesUTF8ByteRange`/`FindDocChangeRefreshes`/`FindStatusStates`。
- 多标签归属：`findHighlightPane`（D2）按 `pane==d.find.pane && 选区==find.selection && 文本==document`，切标签不误归属。

## 缺什么 / 补测

- 独占前台微软拼音：编辑器和查找框各自候选窗位置锚点、多次组合→候选确认→Esc 取消→切标签；记录候选轨迹/最终文本/选区/焦点/DPI；真实输入与实际注入分列。

## 参考（DevTools R05）

- 参考 R05 编辑器/查找会话归属；采纳：会话绑定 + 候选锚点按输入目标。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20ImeCommitOnceNoDup|TestD20ImeBlurCancelNoCommit|TestD20ImeSequentialUpdatesSingleCommit|TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel|TestV705FindMatchesUTF8ByteRange|TestV705FindDocChangeRefreshes|TestV705FindStatusStates' -v   # 0，9 PASS
```

## 源码改动

- 无产品源码改动（复用既有 test）。证据 `checks/D6-ime-find.log`。
