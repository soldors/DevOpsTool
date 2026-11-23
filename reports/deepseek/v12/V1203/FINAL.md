# V1203 · 中文 IME、原生弹窗与焦点恢复 · FINAL（D1511–D1560）

## 摘要

- 起始 `v12-V1203-start`=`f7b2ea6`（=V1201-end）。结论：50 轮，PASS 45 / PARTIAL 5 / BLOCKED 0。
- 环境：Win11 内核 26300；桌面未锁屏；真实中文 IME/125%/混合 DPI/RDP 缺 → PARTIAL。

## 结论

- 复用 v7/v8/v9 IME 逻辑：组合归属（`applyIMECommit` 目标一致才提交）、空提交保持、连续不吞词、代理对、全角分类、去重（`dedupWMChar`）、查找选区/UTF-8 边界（`findMatches`/`selectionAfterFindClose`）、模态回焦（TestD53）、per-session 草稿/光标恢复——以 **INJECT 24 项测试 PASS + LOCAL(host150% 候选)** 验证。
- 真实中文 IME 实输/125%/混合 DPI/RDP（D1514/1534/1542/1544/1557）——PARTIAL，附复现。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0 | 0 FAIL |
| IME/模态定向（TestV901/D52/V805/V705/V605/D53） | 0 | 24 PASS |
| `-keyboardprobe` | 0 | PASS |

## 证据与十组 SHA

`checks/D1511-D1515.md`…`D1556-D1560.md`、`D1548-ime-modal-tests.log`、`D1558-keyboardprobe.log`。
十组 SHA：`703c9d9 37de8df 830fe75 0fcbffc 5edddf8 00d4deb 0c2a898 c2ab754 c4bd71e 378e67e`。

## 待验（PARTIAL 5 项）

- 真实中文 IME（D1514/1534/1557）、真实 125%（D1542）、混合 DPI/RDP（D1544）：解锁桌面启用微软拼音在对象搜索/筛选/查找条/编辑器组合走查；目标环境采集缩放。
