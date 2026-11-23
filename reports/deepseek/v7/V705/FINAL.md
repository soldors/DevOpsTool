# V705 · Scintilla 查找选区、键盘和中文 IME · FINAL（D471–D500）

## 摘要

- 工作树：`…\long-run-v7\deepseek-ui`，分支 `v7-deepseek`；起始 `v7-V705-start` = `39e9381`（= V703-end）
- 结论：30 轮，PASS 29 / PARTIAL 1（D490 真实中文 IME）/ BLOCKED 0。

## 参考出处与采纳（R05）

- DevTools `8970b93`：`internal/modules/sql_query/query_timeout.go`（`beginTabRun`/`releaseTimedOutRun`）的**标签与任务归属**、`schema_refresh.go` 的状态恢复——**采纳思路**：查找高亮不得成为独立执行片段的“任务归属”；
- 查找/UTF-8 选区/IME 以 **OpsTool 自身 Scintilla/Win32 桥接**与 v6 联审为依据（源中无同类「查找」能力，明确记录为本线自研）。
- 适配差异：OpsTool 查找为轻量正则字面量匹配（`findMatches` 返回 UTF-8 字节区间），无 DevTools 的 schema 节点体系。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v7_sql_find_windows.go`（新增）：`selectionAfterFindClose`（关闭恢复用户显式选区）、`runUsesUserSelection`（执行只用用户选区、查找高亮永不作为执行片段）、`utf8RangeValid`（字节范围校验）。
- `cmd/opstool/ui_v6_sql_find_windows.go`（修改）：`sqlFindOpen` 记录打开前用户选区（`findSavedSel`/`findHadUserSel`）；`sqlFindClose` 按 `selectionAfterFindClose` 恢复选区。
- `cmd/opstool/native_windows.go`（修改）：新增 `findSavedSel`/`findHadUserSel` 字段。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV705` | 0 | 5 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-keyboardprobe` | 0 | PASS |

## 证据

- `shots/D493-dpi120.png`（1200×760@120 模拟，实 1500×950）
- `shots/D493-dark.png`（深色 1440×900@96 模拟）

## 待验 / 待接线

- **PARTIAL D490**：真实中文 IME 组合/候选窗位置需真实输入法环境（本会话无），模拟路径由既有 `TestD52ImeCompose*` 覆盖；复现：Win10/11 微软拼音在 SQL 编辑器组合「订单」→核对候选窗位置/Enter 提交/Esc 取消/组合中切查找不残留。
- **查找条键盘路由**（`sql-find-input` 字符/退格/next/prev/close、Ctrl+F/Esc）由 Codex 在 `interaction_windows.go` 接线；处理器/纯函数本线已直测（见 INTEGRATION 最小 diff）。
