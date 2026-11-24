# D5 · Scintilla 中文 IME 和自绘查找焦点 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D5-ime-find-scope.log

## 结论

- IME 组合/提交/失焦与查找边界以 INJECT 实测 PASS：连续更新单次提交、提交一次不重复、失焦/取消不提交、取消后不残留；查找中文 UTF-8 边界与文档刷新 PASS（真值见日志 9 项）。
- **作用域（代码核对 + 复用）**：`onKeyDown` 中 Ctrl+F 仅 `moduleSQL` 拦截（`wParam==vkFind && ctrlDown() && d.app.module==moduleSQL` → `sqlFindOpen()`）；F5 走 `runCurrent()`；二者作用域由现有实现保证（F5 运行、Ctrl+F 查找互不串）。
- **真实微软拼音前台实输（编辑器/查找/切换会话/Esc/候选窗位置/连续提交/失焦）需独占授权桌面**；本会话桌面共用、未做真实 IME 前台驱动 → **PARTIAL**（注入语义 + 作用域核对已覆盖；真实输入单列缺项）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；已装微软拼音；桌面共用（无独占）；WM_IME 注入语义复验。

## 已验（INJECT，`checks/D5-ime-find-scope.log`，9 PASS）

- `TestD20ImeCommitOnceNoDup`、`TestD20ImeBlurCancelNoCommit`、`TestD20ImeSequentialUpdatesSingleCommit`、`TestD20ImeCancelThenEmptyCommit`、`TestD52ImeComposeUpdate/Commit/Cancel`、`TestV705FindMatchesUTF8ByteRange`、`TestV705FindDocChangeRefreshes`。
- 作用域：Ctrl+F 限 SQL 模块、F5 运行（`interaction_windows.go` 现有实现核对）。

## 保留 / 引用前序 + 本轮新增

- 复用 day-v20 D8 D52 IME + V705 查找。**本轮新增**：day-v21 基线复跑 9 用例；核对 Ctrl+F/F5 作用域实现；真实前台输入缺项单列。

## 预期 vs 实际 / 缺什么

- 预期：独占桌面微软拼音实输覆盖编辑器/查找/切会话/Esc/候选窗位置，验证连续提交/失焦/Ctrl+F/F5 作用域，修复可复现重复提交/串焦。
- 实际：注入语义 + 作用域 成立；**真实 IME 前台实输未取得** → PARTIAL。缺：独占授权桌面。补测：启用微软拼音在编辑器/查找框组合→候选↓↑确认→连续提交不重复→Esc 取消→失焦→切会话→Ctrl+F 查找→F5 运行，记录输入序列/最终文本/选区/焦点/候选窗位置/DPI。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20ImeCommitOnceNoDup|TestD20ImeBlurCancelNoCommit|TestD20ImeSequentialUpdatesSingleCommit|TestD20ImeCancelThenEmptyCommit|TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel|TestV705FindMatchesUTF8ByteRange|TestV705FindDocChangeRefreshes' -v   # 0，9 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（复用既有 test）。证据 `checks/D5-ime-find-scope.log`。
