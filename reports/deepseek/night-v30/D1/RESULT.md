# D1 · SQL 结果焦点的生命周期 · RESULT

Status: PASS

Evidence: INJECT|checks/D1-focusclamp.log

## 结论

- **复现并修复结果焦点悬空**（`chrome_windows.go`，本线所有权）：
  - **修前**：每次重绘 `d.hits.reset()` 重建焦点链，但 `focusIndex` **不重新夹紧**。换页/切消息/关闭详情后控件数减少时，`focusIndex >= focusCount`，`focusRect(focusIndex)` 越界 → 当前控件无权接收键（焦点悬空）。
  - **修后**：重绘末 `d.clampFocusIndex()` 把 `focusIndex` 夹紧到 `[0, focusCount-1]`（空链→-1，负值→0），复用 focusAfterPaint 回焦后仍落在有效控件。
- 实测（INJECT，3 PASS）：
  - `TestN30FocusClampAfterShrink`：旧 focusIndex=10、链仅 2 项 → 夹到 1 且可解析。
  - `TestN30FocusClampEmptyAndNegative`：空链→-1；负值→0。
  - `TestN30FocusClampPreserves`：有效 focusIndex 保持、控件正确。
- 全 `cmd/opstool` 回归 23.7s 通过（无副作用）。
- **共享路由**：焦点恢复的 `focusAfterPaint` 应用与 closeInspector 位于 `interaction_windows.go`/chrome 内联；本项仅在 chrome（本线）加夹紧，未改 interaction 公共路由。如需在 interaction 层统一重建焦点策略，交 Codex（最小复现：focusIndex 超越 focusCount 后 onKeyDown 无效）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；合成焦点链。

## 已验（INJECT，`checks/D1-focusclamp.log`，3 PASS）

- 见上：悬空夹紧、空/负夹紧、有效保持。

## 修复前后

- 修前：焦点链缩短后 focusIndex 越界 → 焦点悬空。
- 修后：clampFocusIndex 夹紧到有效范围。

## 参考（R03/R05 结果焦点）

- 参考 R03/R05 结果焦点/键盘；采纳：重绘后夹紧焦点索引。实际采用点：`cmd/opstool/chrome_windows.go clampFocusIndex`（paint 末调用）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30FocusClampAfterShrink|TestN30FocusClampEmptyAndNegative|TestN30FocusClampPreserves' -v   # 0，3 PASS
go test ./cmd/opstool/   # 0，ok 23.7s
```

## 源码改动（本线所有权）

- `cmd/opstool/chrome_windows.go`：新增 `clampFocusIndex()` 并在 paint 末调用。
- 新增 `cmd/opstool/ui_night30_sql_focuslifecycle_windows_test.go`（3 用例）。
