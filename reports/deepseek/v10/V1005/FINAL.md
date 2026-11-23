# V1005 · 真实中文 IME、SQL 查找和 Scintilla 焦点 · FINAL（D1061–D1110）

## 摘要

- 起始 `v10-V1005-start` = `d9f11fd`（= V1003-end）；结论：50 轮，PASS 42 / PARTIAL 8（真实 IME 引擎/真实缩放/多屏/RDP 环境缺失）/ BLOCKED 0。
- 环境：桌面未锁屏；OS Win11 内核 26300；本机 150%。真实中文 IME 引擎不可脚本化 → 相关轮次以 INJECT（模拟消息）证据 + 记录，标 PARTIAL。

## 参考出处（R05）

- DevTools `query_timeout.go` `beginTabRun`/`releaseTimedOutRun`（标签/任务归属）；OpsTool 复用 v9 `inputTarget`/`beginInputComposition`/`applyIMECommit` + `findMatches`/`selectionAfterFindClose`/`runUsesUserSelection`（v7）+ `imeCompose`（ime_windows）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go test ./...` | 0/0 | 通过（0 FAIL） |
| `go test -run 'TestV901|TestD52|TestV805|TestV705|TestV605'` | 0 | 20 subtests PASS (checks/D1063-ime-tests.log) |
| `-smoke -render gdi` / `-keyboardprobe` | 0/0 | PASS |

## 证据与十组 SHA

`checks/D1061-D1065.md`…`D1106-D1110.md`、`D1063-ime-tests.log`、`D1108-*.log`；`shots/D1065-editor.png`、`D1075-dpi144.png`、`D1104-dark-compact.png`。
十组 SHA：`16d078e`(D1061-1065) `358d218`(D1066-1070) `0e1ec6f`(D1071-1075) `f7c6d4b`(D1076-1080) `9edd6d1`(D1081-1085) `7e37404`(D1086-1090) `e1d645c`(D1091-1095) `5aa08dc`(D1096-1100) `591d11a`(D1101-1105) `63577fa`(D1106-1110)。

## 待验（PARTIAL / 复现）

- 真实中文 IME 组合/候选窗/提交/取消：交互桌面启用微软拼音，在 sql-obj-search/filter/sql-find-input/编辑器组合「订单」→核对候选位置/Enter 提交一次/Esc 取消/失焦清理（D1062/D1066/D1081/D1085/D1092/D1106）。
- 真实 125%/多屏不同 DPI/RDP：D1092/D1094/D1095。
