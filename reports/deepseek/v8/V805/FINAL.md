# V805 · 自绘输入和中文 IME 宿主验证 · FINAL（D621–D650）

## 摘要

- 工作树：`…\long-run-v8\deepseek-ui`，分支 `v8-deepseek`；起始 `v8-V805-start` = `efd07ed`（= V803-end）
- 结论：30 轮，PASS 28 / PARTIAL 2（D639 授权 Win11 前台实输、D640 Win7/10 实输）/ BLOCKED 0。

## 参考出处（R05）

- v7 R05：`query_timeout.go`（`beginTabRun`/`releaseTimedOutRun`）标签与任务归属；IMF 复用 Codex 的 `ime_windows.go` `imeCompose` 纯逻辑（`update`/`commit`/`cancel`）。查找/UTF-8 选区以 OpsTool Scintilla 桥为准。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v8_sql_input_windows.go`（+test）：
  - `beginCompose`/`commitCompose`：组合起始目标身份（控件 kind + session），提交只追加发起控件一次（焦点不一致即丢弃）。
  - `shouldCancelComposition`：blur/module-switch/find-close/tab-switch/window-close 取消未提交。
  - `dedupWMChar(prev,cur,isRepeat)`：真假 WM_CHAR 重复去重（长按保留、重复投递丢弃）。
  - `runIgnoresFindHighlightInExec`：执行永不取查找高亮。
  - 复用 `imeCompose`（update 替换/commit 写 result 或回退临时串/cancel 清空）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV805` | 0 | 5 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-keyboardprobe` | 0 | PASS |

## 证据

- `shots/D621-editor-1440.png`、`D633-dpi144.png`（模拟）、`D638-dark.png`
- `checks/D626-D630-compose.txt` … `D646-D650-delivery.txt`
- 六组 SHA：`c0f761b`(D621-625)、`d6b4a39`(D626-630)、`674f23a`(D631-635)、`16ede56`(D636-640)、`095d0de`(D641-645)、`acbc657`(D646-650)。

## 待验（PARTIAL / 复现）

- **D639**：真实中文 IME 实输——headless 无真实输入法；复现：Win11 授权前台启用微软拼音 → SQL 编辑器/查找条/对象搜索/结果筛选分别组合「订单」→核对候选窗位置、Enter 提交一次、Esc 取消、失焦清理。
- **D640**：Win7/Win10 实输——无对应环境；模拟消息（`TestV805*`/`TestD52*`）与真机记录分列。
