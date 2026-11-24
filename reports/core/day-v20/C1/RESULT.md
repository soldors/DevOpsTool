# C1 · 大整数和高精度小数精确排序与筛选

Status: PASS
Evidence: INJECT|checks/c1-before.log
Evidence: INJECT|checks/c1-after.log
Evidence: INJECT|checks/c1-after-386.log
Evidence: INJECT|checks/c1-package-amd64.log
Evidence: BUILD|checks/c1-vet.log
Evidence: SOURCE|checks/reference-8970b93.txt

## 结论

- 从核心入口复现 D9 两个反例：`9007199254740993` 与 `9007199254740992`、`0.10000000000000001` 与 `0.1` 修复前均被 `CompareCells` 判为相等；`MatchCell` 的等值、大于和范围筛选同步出现错误。
- `parseNumeric` 改用 `math/big.Rat` 解析有限十进制与科学计数法，`CompareCells` 与 `MatchCell` 共用 `compareNumericText`，不再经过 `float64`。
- 保留 NULL 最小、双方可解析才按数值比较、失败回退 UTF-8 文本序、稳定排序和快照原值字节；公共接口和 `ResultSnapshot` 字段形状未变。
- 新增回归覆盖升降序、等值/范围筛选、科学计数、负数、相同数值不同表示、普通浮点文本、非法数值回退，以及排序后快照未被修改。

## 实际环境

- OS：Windows 11 专业版 build 26300。
- Go：go1.26.1；amd64 与 386 均在当前 Windows 主机执行。
- 数据：合成 `core.Cell` / `core.ResultSnapshot`，无网络、前台或真实数据库依赖。

## 修复前与修复后

- 修复前：`go test ./internal/core/result -run '^TestC1' -count=1 -v` 退出 1；日志明确记录两个 D9 反例比较为 0，筛选和排序断言失败。
- 修复后：同一命令退出 0；`TestC1ExactNumericCompare`、`TestC1ExactNumericFilter`、`TestC1ExactNumericViewFilter`、`TestC1ExactNumericSortAndSnapshot` 全部通过。
- x86：`GOARCH=386 go test ./internal/core/result -run '^TestC1' -count=1 -v` 退出 0。
- result 包全量：`go test ./internal/core/result -count=1` 退出 0。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestC1' -count=1 -v   # before: 1
go test ./internal/core/result -run '^TestC1' -count=1 -v   # after amd64: 0
GOARCH=386 go test ./internal/core/result -run '^TestC1' -count=1 -v   # after 386: 0
go test ./internal/core/result -count=1   # 0
```

## DevTools 参考

参考提交 `8970b93a09a03c877a8a8fedff5a75b55bf39013`。实际阅读的文件、函数和用途登记在 `checks/reference-8970b93.txt`。C1 的数值语义依据 OpsTool 核心契约与 D9 证据实现，未复制 DevTools 数值比较器。

## Codex 联调清单

- DeepSeek 的 `TestD20SharedCompareBigIntPrecisionRepro` 当前只记录比较为 0 的旧现象，不在 Core 所有权内。联审时应改为断言 `9007199254740993 > 9007199254740992`、`0.10000000000000001 > 0.1`，再复验 UI 网格升降序。
- UI 网格绘制路径已调用 `core/result.CompareCells`；Core 未改窗口、路由、适配器或 SQL 执行权限。
