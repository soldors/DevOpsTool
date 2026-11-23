# V901 · 自绘输入与真实中文 IME · FINAL（D711–D760）

## 摘要

- 工作树：`…\long-run-v9\deepseek-ui`，分支 `v9-deepseek`；起始 `v9-V901-start` = `26d12b0`（= `v9-ui-baseline`，`0defea0` 为祖先）
- 结论：50 轮，PASS 46 / PARTIAL 4（D725 候选位置截图、D741/D743 真实 IME 走查/录制、D749 RDP）/ BLOCKED 0。
- **重要环境限制（如实）**：本会话桌面**处于锁屏**（锁屏时钟 14:02），前台原生截图与真实输入法交互均被阻塞；相关轮次标 PARTIAL 并写复现步骤，不虚增 PASS。

## 参考出处与采纳

- DevTools R05（`query_timeout.go` `beginTabRun`/`releaseTimedOutRun` 的标签/任务归属）→ OpsTool `inputTarget().sqlID` + `applyIMECommit` 目标相等才提交（v8 已合入，本包复查）。
- DevTools R09（`layout/shell.go` `layoutWindowButton`/`palette`）→ 窗口/图标（见 V909）。
- 复用 v8 已合并入口：`inputTarget`/`beginInputComposition`/`applyIMECommit`（目标变更拒绝）/`cancelInputComposition`；`ime_windows.go` `handleIME`/`imeCompose`（Codex）。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v9_sql_ime_windows.go`（+test）：
  - `imeShouldAppend`（空提交保持草稿 D726）、`imeConsumeTwice`（连续提交不吞词 D727）、`repeatedKeyIndependent`（重复相同键各生效 D719）、`surrogatePairToRune`（合法代理对/U+1F600，未配对非法 D731）、`classifyInputRunes`（中文/数字/全角 D732）、`utf16WellFormed`（D731/D735）。
- 6 项 `TestV901*` 全 PASS。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV901` | 0 | 6 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-keyboardprobe` | 0 | PASS |
| `GOARCH=amd64/386 go build` | 0/0 | x64 `C591B0..5EB27D`；x86 `A77EDF..753D14` |

## 证据与十组 SHA（本包内递进）

`checks/D711-D720-baseline.txt`…`D760-seal.txt`；D755 probe 日志、D756 directed 日志。
组 SHAs：`0a8dc5d`(D711-715) `d3e3e3c`(D716-720) `ff93e4f`(D721-725) `c83bc32`(D726-730→实际覆盖至740) `4d7d8f2` `4353367` `eeeb468` `5663f9b` `22d0b93` `b6e8143`（10 组，见 CSV Commit 列对应各轮）。

## 待验（PARTIAL / 复现）

- **D725/D741/D743**：真实中文 IME 与候选窗位置——解锁桌面后启用微软拼音，在 `sql-obj-search`/`sql-find-input`/`filter` 组合「订单」→核对候选窗贴近光标、Enter 提交一次、Esc 取消、失焦清理；截候选位置对照图。
- **D749**：RDP 重连后输入——RDP 会话重连后复测自绘输入。
- 真实系统 100/125/150%（本机 150%，96/120/144 为 `-forcedpi` 模拟）、Win7/Win10 输入上下文。
