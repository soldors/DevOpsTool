# SQL 编辑器交付 · 证据与缺项

## 环境
- 分支 `codex/deepseek-sql-editor`（自 `3390184b` 建立），工作树 `D:/Codes/DevOpsTool/.cache/long-run-v4/codex-integration`。
- 交互桌面会话处于锁定状态（截图时捕获到锁屏），因此**本轮未能取得真实窗口截图**；截图测试已入库并可用，解锁后一条命令即可复跑：
  `$env:GLM_EDITOR_SHOT='reports/sql-editor/shots'
go test ./cmd/opstool -run TestSQLEditorShot -count=1`

## 已实现
1. 方言感知格式化 `internal/core/sqltext`：
   - 关键字大写、子句换行、语句间空行、括号缩进；
   - 字符串、行/块注释、PostgreSQL `$tag$…$tag$`、双引号标识符、SQL Server `[..]`（含 `]]`）原样保留；
   - 未闭合字面量/注释/括号返回错误，调用方保留原文并提示。
2. 编辑器入口：工具带「格式化」按钮 + `Ctrl+Shift+F`；有选区只格式化选区，否则全文；`UndoGroup` 合并为单步撤销。
3. 行号栏宽度按行数动态计算（万行不裁切），在 `SCN_MODIFIED` 时更新，DPI 感知。
4. Pane 新增原生能力：`ReplaceRange`、`UndoGroup`、`LineCount`、`UpdateGutterWidth`、`EOLMode`、`Encoding`、`Undo`。

## 初次交付记录
- `go test ./internal/core/sqltext ./cmd/opstool -run "TestFormat|TestSQLFormat|TestSQLLineNumber|TestSQLEOL" -count=1` → 全部通过（格式化 8 项 + 原生编辑器 5 项）。
- `go test ./... -count=1` → **未通过全仓门禁**：整个 cmd/opstool 包在 600s 超时；定位到 `TestV33FindCloseRefocus`（单跑 53s，锁定桌面下焦点等待超时）为挂起点。此为环境相关慢测，非格式化/行号改动引入；需在解锁桌面环境复核。
- `go vet ./...` → 0；`go build ./...`（amd64、386）→ 0。

## 初次交付缺项
- **真实窗口截图**：桌面会话锁定，无法抓取；测试已就绪，需解锁后复跑。
- **系统 IME 组字、物理显示器 DPI 切换、目标系统**：未实测（当前仅模拟 150 DPI 渲染路径 + 单元断言）。
- 补全弹窗为独立 listbox 子窗口，未纳入截图抓取范围。
- 原型对照的像素级差异（正文留白、行距、gutter 分隔线颜色）尚无截图证据，待解锁后补齐。

## 复跑
```powershell
$env:GLM_EDITOR_SHOT='reports/sql-editor/shots'
go test ./cmd/opstool -run TestSQLEditorShot -count=1
go test ./... -count=1
go vet ./...
$env:GOARCH="amd64"; go build ./...
```

## 主线联审结果

- 修正无选区时的替换范围，选区格式化现在校验完整文档的词法边界，保留选区方向并支持单步撤销。保留 PostgreSQL 参数、转义字符串、嵌套注释和 CRLF。SQL Server 使用方括号语法并保留标识符大小写。
- 行号栏依据 Scintilla 设置的最终 DPI 和实际行号字体测量。工具带按可用宽度显示编码、换行模式和光标位置。补齐原生缩进、括号标记及函数高亮。
- 查找回焦的旧用例改用内存绘图，原生编辑器与焦点断言保留。此前超时在联审的全量验证中未重现。
- 渲染截图用 GDI 内存画布及真实 Scintilla 的 WM_PRINTCLIENT 获取，已经取得浅色、深色、760 宽和 150% 缩放的编辑器画面。该证据验证绘制输出。独立补全弹窗截图、实体输入法、物理显示器 DPI 切换及 Win7 目标机尚未实测。
- 复用主线现有的补全功能。SQL Server 真库元数据补全仍缺该驱动的补全接口接入。
