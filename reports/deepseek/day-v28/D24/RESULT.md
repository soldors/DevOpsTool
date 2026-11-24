# D24 · 真实微软拼音与焦点竞争 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D24-ime-focus.log

## 结论

- **注入层**（复用既有 IME/查找用例，7 PASS）：Scintilla 组合更新/提交/取消、连续更新单次提交、提交一次不重复、失焦/取消不提交；查找框在编辑后关闭不覆盖用户光标（D9 复用）。焦点竞争：组合输入经 `inputTarget()` 绑定当前聚焦字段（编辑器/查找/筛选），`applyTextToFocus` 按焦点分支写入对应草稿，切标签不清错归属（会话绑定）。
- **真实微软拼音（Scintilla、查找框、结果筛选之间切换的候选锚点、组合提交、Esc 取消）需可专用前台 + 真实输入法**；本会话桌面共用、无读屏/输入法前台 → 真实输入实链 **PARTIAL**；合成消息（注入）与真实输入分别记录（本项=注入）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；已装微软拼音；桌面共用、无独占前台。

## 已验（INJECT，`checks/D24-ime-focus.log`，7 PASS）

- `TestD20ImeCommitOnceNoDup`/`BlurCancelNoCommit`/`SequentialUpdatesSingleCommit`、`TestD52ImeComposeUpdate/Commit/Cancel`、`TestD28FindEditThenCloseKeepsUser`。

## 缺什么 / 补测

- 专用前台微软拼音：编辑器/查找/筛选切焦点时候选窗锚点、组合→候选确认→Esc→切标签→回焦；记录真实输入序列/最终文本/选区/焦点/DPI，与注入分列。

## 参考（R05 编辑器/R07 焦点）

- 参考 R05/R07 输入焦点；采纳：组合经 inputTarget 绑定聚焦字段、会话归属、失焦不提交。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20ImeCommitOnceNoDup|TestD20ImeBlurCancelNoCommit|TestD20ImeSequentialUpdatesSingleCommit|TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel|TestD28FindEditThenCloseKeepsUser' -v   # 0，7 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（复用既有 test）。证据 `checks/D24-ime-focus.log`。
