# D10 · SQL 历史详情与主题工作区 · RESULT

Status: PASS

Evidence: INJECT|checks/D10-history-theme-tests.log
Evidence: LOCAL|shots/D10-light.png
Evidence: LOCAL|shots/D10-dark.png

## 结论

- 从现行历史详情验证主题/工作区/键盘/前插（R06/R09）：
  - **浅深主题 token 可用**：`newTheme(false/true)` + `newNativePainter` 取色有效（历史详情绘制依赖），两主题浅深截图归档（1000×720 紧凑窗）。
  - **缩小工作区**：紧凑 1000×720 布局有效，历史详情可开（`查询 A`）、键盘关闭置 `restoreFocus`（回焦）。
  - **新记录前插（含长文本 title）**：前插后详情仍显示原选中「查询 B」（帧快照身份，不被长文本/新记录覆盖）。
- 真实同尺寸窗口/绘制命中与闭合后焦点截图在 LOCAL 交付（light/dark）；完整客户端路径长文本/焦点边界以状态断言覆盖。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；内存绘制/紧凑布局 + 真实截图。

## 已验（INJECT，`checks/D10-history-theme-tests.log`，3 PASS）

- `TestD20HistoryThemeTokens`：浅/深主题 `Text/Muted` token 非零（两主题可用）。
- `TestD20HistoryShrinkOpenClose`：紧凑 1000×720 results 非塌陷；详情开→键盘关闭回焦。
- `TestD20HistoryPrependLongText`：前插长标题记录后详情仍「查询 B」。

## 已验（LOCAL 截图，`shots/D10-light.png` / `D10-dark.png`）

- 浅色/深色同尺寸紧凑窗历史工作区截图。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v16/day-v18 历史详情、主题 token。**本轮新增**：主题×紧凑工作区×键盘关闭×长文本前插组合验证 + 浅深截图。

## 预期 vs 实际

- 预期：现行历史详情验证浅深主题、缩小工作区、键盘关闭及新记录前插；补齐长文本与焦点边界；条件可用取真实窗口/绘制命中+布局/运行态/闭合焦点。
- 实际：主题 token/紧凑开闭回焦/长文本前插 全部成立（INJECT）+ 浅深截图（LOCAL）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20HistoryThemeTokens|TestD20HistoryShrinkOpenClose|TestD20HistoryPrependLongText' -v   # 0，3 PASS
night_capture.ps1（light/dark 1000x720）   # 两图
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v20_a11y_historytheme_windows_test.go`（3 用例）。证据：`checks/D10-history-theme-tests.log`、`shots/D10-light.png`、`D10-dark.png`。
