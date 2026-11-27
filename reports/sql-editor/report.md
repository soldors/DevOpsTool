# SQL 编辑器交付 · 证据与缺项

## 环境
- 分支 `codex/deepseek-sql-editor`（自 `3390184b` 建立），工作树 `D:/Codes/DevOpsTool/.cache/long-run-v4/codex-integration`。
- 交互桌面会话处于锁定状态（截图时捕获到锁屏），因此**本轮未能取得真实窗口截图**；截图测试已入库并可用，解锁后一条命令即可复跑：
  `GLM_EDITOR_SHOT=reports/sql-editor/shots go test ./cmd/opstool -run TestSQLEditorShot -count=1`

## 已实现
1. 方言感知格式化 `internal/core/sqltext`：
   - 关键字大写、子句换行、语句间空行、括号缩进；
   - 字符串、行/块注释、PostgreSQL `$tag$…$tag$`、双引号标识符、SQL Server `[..]`（含 `]]`）原样保留；
   - 未闭合字面量/注释/括号返回错误，调用方保留原文并提示。
2. 编辑器入口：工具带「格式化」按钮 + `Ctrl+Shift+F`；有选区只格式化选区，否则全文；`UndoGroup` 合并为单步撤销。
3. 行号栏宽度按行数动态计算（万行不裁切），在 `SCN_MODIFIED` 时更新，DPI 感知。
4. Pane 新增原生能力：`ReplaceRange`、`UndoGroup`、`LineCount`、`UpdateGutterWidth`、`EOLMode`、`Encoding`、`Undo`。

## 验证
- `go test ./internal/core/sqltext ./cmd/opstool -run "TestFormat|TestSQLFormat|TestSQLLineNumber|TestSQLEOL" -count=1` → 全部通过（格式化 8 项 + 原生编辑器 5 项）。
- `go test ./... -count=1` → **未通过全仓门禁**：整个 cmd/opstool 包在 600s 超时；定位到 `TestV33FindCloseRefocus`（单跑 53s，锁定桌面下焦点等待超时）为挂起点。此为环境相关慢测，非格式化/行号改动引入；需在解锁桌面环境复核。
- `go vet ./...` → 0；`go build ./...`（amd64、386）→ 0。

## 未完成/未实测（如实记录）
- **真实窗口截图**：桌面会话锁定，无法抓取；测试已就绪，需解锁后复跑。
- **系统 IME 组字、物理显示器 DPI 切换、目标系统**：未实测（当前仅模拟 150 DPI 渲染路径 + 单元断言）。
- 补全弹窗为独立 listbox 子窗口，未纳入截图抓取范围。
- 原型对照的像素级差异（正文留白、行距、gutter 分隔线颜色）尚无截图证据，待解锁后补齐。

## 复跑
```powershell
GLM_EDITOR_SHOT=reports/sql-editor/shots go test ./cmd/opstool -run TestSQLEditorShot -count=1
go test ./... -count=1
go vet ./...
$env:ARCH="amd64"; go build ./...
```

