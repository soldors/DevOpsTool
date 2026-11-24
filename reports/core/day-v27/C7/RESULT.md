# C7 · 分词语料和属性回归

Status: PASS
Evidence: BUILD|checks/c7-tests-amd64.log
Evidence: BUILD|checks/c7-tests-386.log
Evidence: BUILD|checks/c7-fuzz-amd64.log
Evidence: BUILD|checks/c7-stress-amd64.log
Evidence: BUILD|checks/c7-package-amd64.log
Evidence: BUILD|checks/c7-package-386.log
Evidence: BUILD|checks/c7-vet-amd64.log
Evidence: LOCAL|checks/c7-env.txt

## 结论

C7 为属性验收项，未发现新的生产缺陷，本项只新增测试。C3 的 Unicode dollar tag 与标识符相邻美元符号修复进入确定性语料。

## 覆盖

`internal/core/sqltext/corpus_property_test.go`：

- 14 组确定性语料：空脚本、纯注释、普通多条 SQL、字符串/双引号标识符、E 字符串、Unicode/空 dollar tag、标识符内 `$`、位置参数、嵌套/行注释、未闭合字符串/dollar/注释。
- 每条语料验证 Statement 区间有序、不重叠、`script[Start:End] == Text`、UTF-8 边界完整。
- 对脚本每个字节偏移调用 `Locate`，返回值必须与 `SplitAll` 的规范区间完全一致。
- 300 个固定种子、最多 24 个 token 且限制 512 字节的随机脚本重复同样属性。
- `FuzzDay27C7SplitAllRanges` 提供 4 个种子，限制输入 1024 字节且仅接受有效 UTF-8。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^TestDay27C7' -count=1 -v   # amd64/386: 0
go test ./internal/core/sqltext -run '^$' -fuzz '^FuzzDay27C7SplitAllRanges$' -fuzztime=10s -parallel=2   # 0，121,704 次执行
go test ./internal/core/sqltext -run '^TestDay27C7' -count=100   # 0
go test ./internal/core/sqltext -count=1   # amd64/386: 0
go vet ./internal/core/sqltext   # 0
```

环境：Windows、Go 1.26.1；amd64 与 386。

## Codex 联调清单

- `SplitAll/Locate` 公共契约未变；前台可继续使用字节偏移。
- 未加入 U& 转义串或 psql 命令，符合现有包边界。
