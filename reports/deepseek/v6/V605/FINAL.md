# V605 · Scintilla 编辑与键盘操作完善 · FINAL（D321–D350）

## 摘要

- 工作树：`…\long-run-v6\deepseek-ui`，分支 `v6-deepseek`
- 起始：`v6-V605-start` = `32a2bbc`（= V603-end）
- 结论：30 轮 PASS 30 / PARTIAL 0 / BLOCKED 0。新增**编辑器轻量查找**（可独立测试），其余编辑/键盘/IME/DPI 在既有实现复验通过；真实 IME 与屏幕阅读器待实机。

## 主要实现

- **轻量查找**（D324–D330）：`ui_v6_sql_find_windows.go` 提供 `findMatches`（大小写不敏感、非重叠、UTF-8 子串，覆盖中文/换行）、`findStep`（环绕步进）、`sqlFindOpen/Close/Append/Backspace/Next/Prev/Refresh`；`internal/editor` 新增 `Pane.SetSelection`（`sciSetSel`）把匹配区间设为选区。`paintFindBar` 在编辑器顶部绘制查找条（输入/`当前/总数`/上一个/下一个/关闭），各控件 `addFocus` 带可读标签。关闭后回焦编辑器。
- 复用：跨标签草稿/光标/滚动恢复（`saveSessionView`/`activateSession`）、F5/Ctrl+Enter/Ctrl+Tab 分派（editor `windowProc`）、IME 组合（`TestD52*`）、Scintilla 子窗裁剪（WS_CLIPCHILDREN）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/` | 0 | 全 ok |
| `go test -run TestV605 -v` | 0 | 7 项 PASS（含查找条渲染） |
| `-smoke -render gdi` / `-keyboardprobe` | 0 | PASS（SQL 28 焦点区，0 空标签） |

## 样本（Win11 内核 AMD64, Go1.26.1, 本机 150%）

- `shots/D346-editor.png`（编辑器 1440×900@96 模拟）
- `shots/D331-dpi120.png`（1200×760@120 模拟，实 1500×950）
- `shots/D344-dark-dpi144.png`（深色 1000×720@144 模拟，实 1500×1000）

## 待验 / 待接线

- **查找输入路由**：查找条文本框字符/退格/上下一个/Esc 需 Codex 在 `interaction_windows.go` 接线（`case "sql-find-input"` 追加→`sqlFindAppend`，退格→`sqlFindBackspace`，`sql-find-next/prev/close`→对应处理器，Esc 关查找）。未接线前查找条可绘制/可测，但键入口不落库（如实记录）。
- 真实中文 IME 组合/候选位置、屏幕阅读器播报：待实机（`TestD52ImeCompose*` 覆盖模拟路径）。
