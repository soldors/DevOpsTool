# D6 · 微软拼音组合和查找交互 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D6-ime-find.log

## 结论

- **注入语义 + 查找状态**（复用既有）：IME 组合更新/提交/取消、连续更新单次提交、提交一次不重复、失焦/取消不提交；查找中文 UTF-8 边界、文档刷新、状态——全 PASS（9 项）。
- **真实微软拼音前台组合（编辑器与自绘查找框的候选窗锚点、多次组合、Esc 取消、切标签）需独占授权前台 + 真实 IME**；本会话桌面共用 → 真实输入实链 **PARTIAL**（注入 + 查找状态已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；已装微软拼音；桌面共用、无独占前台；WM_IME 注入语义复验。

## 已验（INJECT，`checks/D6-ime-find.log`，9 PASS）

- `TestD20ImeCommitOnceNoDup`/`BlurCancelNoCommit`/`SequentialUpdatesSingleCommit`、`TestD52ImeComposeUpdate/Commit/Cancel`、`TestV705FindMatchesUTF8ByteRange`/`FindDocChangeRefreshes`/`FindStatusStates`（含中文 + 补充平面边界）。

## 保留 / 引用前序 + 本轮新增

- 复用 day-v20/v22 IME/find 注入。**本轮新增**：day-v23 基线复跑 9 用例（含真实编辑器选区/光标已有 D2 覆盖）。

## 缺什么 / 补测

- 独占前台微软拼音：编辑器/查找框组合→候选窗位置→多次组合→Esc 取消→切标签→Ctrl+F；记录候选窗轨迹、最终文本/选区、焦点、DPI；区分注入与实际输入。

## 参考（DevTools R05）

- 参考 DevTools 编辑器状态/查找；本线复用既有 IME 组合语义。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20ImeCommitOnceNoDup|TestD20ImeBlurCancelNoCommit|TestD20ImeSequentialUpdatesSingleCommit|TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel|TestV705FindMatchesUTF8ByteRange|TestV705FindDocChangeRefreshes|TestV705FindStatusStates' -v   # 0，9 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（复用既有 test）。证据 `checks/D6-ime-find.log`。
