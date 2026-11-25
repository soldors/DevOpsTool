# D55 · SQL CSV 实体保存矩阵 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D55-csvsave.log

## 结论

- 注入层（`exportDialogTarget` + `ops_windows.go exportCSV`）：活动快照保护（换代写原快照）、旧目标保护（拒绝覆盖保旧文件）、关窗中止——见 `TestN30ExportSnapshotSwap/CancelRefuse/Closed`（`D55-csvsave.log`）。
- **真实原生保存的 UTF-8 文件名、路径、取消/覆盖与文件读回**需专用桌面 + PID/HWND/owner 绑定驱动；本会话桌面共用 → **PARTIAL**（选择器注入已验，实体保存待专用桌面）。

## 实际环境

- Win11 build 26300；临时目录；桌面共用。

## 已验（INJECT，`checks/D55-csvsave.log`）

- 快照保护、旧目标保护、关窗中止。

## 缺什么 / 补测（PARTIAL）

- 专用桌面：UTF-8 文件名/路径、取消/覆盖/读回；选择器注入单列。见 D44 归属驱动。

## 参考（R05 导出/R09 窗口）

- 参考导出实体保存；采纳：快照/旧目标/关窗 + 实体待前台。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30ExportSnapshotSwap|TestN30ExportClosed|TestN30ExportCancelRefuse' -v   # 0，3 PASS
```
