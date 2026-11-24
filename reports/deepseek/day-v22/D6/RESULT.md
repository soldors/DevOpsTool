# D6 · 中文输入和查找状态 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D6-ime-find-state.log

## 结论

- **真实 Scintilla 编辑器 HWND（D4 夹具）** 写入中文并验证：CJK 文本 UTF-8 往返一致（`-- 中文注释\nSELECT '数据' AS 列;`）；**UTF-8 选区** 选中「数据」字节区间 `[24,30]` roundtrip 正确；光标设定后行列可读。查找中文 UTF-8 边界与文档刷新、状态 PASS。
- **注入语义**（复用）：IME 组合更新/提交/取消、连续更新单次提交、提交一次不重复、失焦/取消不提交、取消后不残留——全部 PASS。
- **真实微软拼音前台组合（编辑器/查找/切会话/Esc/候选窗位置的实际输入序列）需独占授权桌面**；本会话桌面共用 → 真实 IME 前台阶 **PARTIAL**（注入 + 真实编辑器 HWND 层已覆盖文本/选区/查找状态）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实 Scintilla（`editor.Load()`）；已装微软拼音；桌面共用、无独占前台。

## 已验（INJECT，`checks/D6-ime-find-state.log`，10 PASS）

- `TestD22RealEditorCJKTextAndSelection`：真实编辑器 CJK 文本往返 + 选区 [24,30]（`数据`）。
- `TestD20ImeCommitOnceNoDup`/`BlurCancelNoCommit`/`SequentialUpdatesSingleCommit`、`TestD52ImeComposeUpdate/Commit/Cancel`、`TestV705FindMatchesUTF8ByteRange`/`FindDocChangeRefreshes`/`FindStatusStates`。

## 分层

- 注入层（IME 组合语义 + 查找状态）：PASS。
- 真实编辑器 HWND 层（CJK 文本/UTF-8 选区）：PASS。
- 真实拼音前台输入：缺（PARTIAL，需独占）。

## 保留 / 引用前序 + 本轮新增

- 复用 day-v20/v21 IME/find 注入。**本轮新增**：真实 Scintilla HWND CJK 文本 + UTF-8 选区断言。

## 缺什么 / 补测

- 独占前台启用微软拼音：编辑器/查找框组合→候选确认→切会话→Esc→失焦，记录输入序列/最终文本/选区/焦点/候选窗位置；对照本项注入结论。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD22RealEditorCJKTextAndSelection|TestD20ImeCommitOnceNoDup|TestD20ImeBlurCancelNoCommit|TestD20ImeSequentialUpdatesSingleCommit|TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel|TestV705FindMatchesUTF8ByteRange|TestV705FindDocChangeRefreshes|TestV705FindStatusStates' -v   # 0，10 PASS
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v22_ime_findstate_windows_test.go`（1 用例）。无产品源码改动。
