# D6 · 编辑器与查找框的真实微软拼音 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D6-ime-find.log

## 结论

- **注入层**（复用既有 IME/查找用例，9 PASS）：IME 组合更新/提交/取消、连续更新单次提交、提交一次不重复、失焦/取消不提交；查找中文 UTF-8 边界、文档刷新、状态。组合/候选属编辑器与查找框同一 `inputTarget` 路径（D2 day-v25 会话归属）。
- **真实微软拼音（候选窗位置、组合提交、切标签、取消、回焦）需独占授权前台 + 真实输入法**；本会话桌面共用 → 真实输入实链 **PARTIAL**（注入已覆盖组合/提交/取消语义与查找边界）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；已装微软拼音；桌面共用、无独占前台。

## 已验（INJECT，`checks/D6-ime-find.log`，9 PASS）

- `TestD20ImeCommitOnceNoDup`/`BlurCancelNoCommit`/`SequentialUpdatesSingleCommit`、`TestD52ImeComposeUpdate/Commit/Cancel`、`TestV705FindMatchesUTF8ByteRange`/`FindDocChangeRefreshes`/`FindStatusStates`。

## 缺什么 / 补测

- 独占前台微软拼音：编辑器/查找框候选窗锚点、多次组合→候选确认→Esc 取消→切标签→回焦；记录真实输入序列/最终文本/选区/焦点/DPI，与注入分列。

## 参考（R05）

- 参考 R05 编辑器/查找输入。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20ImeCommitOnceNoDup|TestD20ImeBlurCancelNoCommit|TestD20ImeSequentialUpdatesSingleCommit|TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel|TestV705FindMatchesUTF8ByteRange|TestV705FindDocChangeRefreshes|TestV705FindStatusStates' -v   # 0，9 PASS
```

## 源码改动

- 无产品源码改动（复用既有 test）。证据 `checks/D6-ime-find.log`。
