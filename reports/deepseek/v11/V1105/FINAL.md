# V1105 · SQL 中文输入、查找和模态焦点闭环 · FINAL（D1311–D1360）

## 摘要

- 起始 `v11-V1105-start`=`24ec141`（=V1103-end）。结论：50 轮，PASS 44 / PARTIAL 6 / BLOCKED 0。
- 环境：Win11 内核 26300；桌面未锁屏；真实中文 IME/125%/RDP/前台 IMDb 缺 → 相关轮次 PARTIAL。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0/0/0 | 0 FAIL |
| IME/查找定向（TestV901/D52/V805/V705/V605/FollowupCopy） | 0 | 29 PASS |
| `-keyboardprobe` / `-smoke gdi` | 0 | PASS |

## 结论

- 自绘输入组合归属（v8 `applyIMECommit` 目标一致）、重复/取消/代理对（v9 `ime*`）、查找选区/UTF-8 边界（v7 `findMatches`/`selectionAfterFindClose`）、模态回焦（TestD53）、当前 DPI 候选锚点（LOCAL host150%）等以 INJECT/LOCAL 验证 PASS。
- 真实中文 IME 实输/125%/混合 DPI/RDP（D1314/1331/1334/1342/1344/1357）——PARTIAL，附复现。

## 证据与十组 SHA

`checks/D1311-D1315.md`…`D1356-D1360.md`、`D1346-D1349-ime-tests.log`、`D1354-keyboardprobe.log`、`D1358-gdi-smoke.log`。
十组 SHA：`6d7794f 6713d5e 50c90ce 635cb96 0ccbd23 591bd1d eb2b05b 9071d93 679d304 b857aa1`。

## 待验（PARTIAL 6 项）

- 真实中文 IME 实输/候选（D1314/1331/1334/1357）：解锁桌面启用微软拼音在 sql-obj-search/filter/sql-find-input/编辑器组合走查。
- 真实 125%/混合 DPI/RDP（D1342/1344）：目标环境采集。
