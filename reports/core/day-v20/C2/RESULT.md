# C2 · 结果视图分页边界与稳定行身份

Status: PASS
Evidence: INJECT|checks/c2-before.log
Evidence: INJECT|checks/c2-after.log
Evidence: INJECT|checks/c2-after-386.log
Evidence: INJECT|checks/c2-package-amd64.log
Evidence: BUILD|checks/c2-vet.log

## 结论

- 修复前 `View.Page(1, MaxInt)` 在 `offset + limit` 处发生整数溢出，随后 `make` 触发 `runtime error: makeslice: cap out of range`。
- 修复后先计算安全剩余量 `len(v.order)-offset`，仅在 `limit` 小于剩余量时执行加法；超大 limit 收敛到末页，不再溢出。
- 新增 `Sort → Filter → Page → Rows` 回归：重复值稳定、筛选缩减、非零 offset、尾页、空页、`RowID` 与原始行号一致、筛除行不可查、Reset 恢复，并核对快照内容未变。
- 公共接口、`RowID` 格式和快照契约未变。

## 实际环境

- Windows 11 专业版 build 26300；Go go1.26.1。
- amd64 与 386 均执行 `TestC2`；使用合成快照，无前台或数据库依赖。

## 修复前与修复后

- 修复前：`go test ./internal/core/result -run '^TestC2' -count=1 -v` 退出 1，溢出用例触发可恢复 panic；其余身份链用例通过。
- 修复后：同一命令 amd64/x86 均退出 0；result 包全量退出 0。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestC2' -count=1 -v   # before: 1
go test ./internal/core/result -run '^TestC2' -count=1 -v   # after amd64: 0
GOARCH=386 go test ./internal/core/result -run '^TestC2' -count=1 -v   # after 386: 0
go test ./internal/core/result -count=1   # 0
go vet ./internal/core/result   # 0
```

## DevTools 参考

参考 `8970b93` 的 `internal/ui/components/datagrid_filter.go:VisibleDataIndices` 与 `datagrid_visible_indices_test.go`：视图顺序必须携带原始行索引，跨边界结果需复制，nil 恒等映射与显式空结果不能混淆。C2 沿用 OpsTool 现有 `Rows()` 空视图返回 nil 的公共语义，未改接口；C4 会在导出请求层明确 nil 与显式空切片。

## Codex 联调清单

- UI 分页调用 `View.Page` 即可获得溢出修复；Core 未改窗口或路由。
- 如联审需要统一 `Rows()` 空结果的 nil/empty 语义，应另行裁决公共契约，Core 未擅自改变。
