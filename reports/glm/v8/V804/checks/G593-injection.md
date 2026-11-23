# G593/G616 · 另存为注入方案（Codex 最小补丁）

## 提案
```go
// ops_windows.go saveAnyFileDialog 首部（2 行）：
if saveDialogHook != nil {
    return saveDialogHook(title, defaultName)
}
```
- `saveDialogHook` 包级变量（`func(title, default string) string`）由本线文件定义；
  测试注入临时路径 → startDownload 全链路无头可跑（fxtest 回环 + 覆盖策略）。
- 覆盖确认同理：`overwriteConfirmHook`（返回 IDYES/IDNO）替代 MessageBoxW。

## 接线后 E2E
1. 注入返回新路径 → fxtest 下载 → 字节/哈希 → UI 进度 100%。
2. 注入后目标已存在 → 覆盖确认 hook 返回 IDNO → 取消且原文件不变；IDYES → 覆盖。
3. Esc/取消 → 不启动、无目标文件。
