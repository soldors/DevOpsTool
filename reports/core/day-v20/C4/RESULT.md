# C4 · CSV 冻结行序与列投影

Status: PASS
Evidence: INJECT|checks/c4-before.log
Evidence: INJECT|checks/c4-after.log
Evidence: INJECT|checks/c4-after-386.log
Evidence: INJECT|checks/c4-package-amd64.log
Evidence: BUILD|checks/c4-vet.log

## 结论

- 修复前 `Start` 把调用方 `Order`/`Columns` 切片直接传给后台 goroutine；在现有 `running` 事件同步点修改切片后，CSV 行序和列投影随调用方改变。
- `Start` 与 `StartSync` 在启动前通过 `freezeRequest` 复制非 nil 的 `Order`/`Columns`，保留 nil 与显式空切片区别；快照本体仍按既有不可变契约使用，不复制业务数据。
- 新增真实临时文件回归：C2 的 `View.Rows().Index` 驱动导出，结果与排序/筛选视图一致，`Outcome.RowsWritten` 与实际数据行一致，`Outcome.Bytes` 与文件字节一致，快照未被修改。
- 明确并验证：nil Order=全部原始行；显式空 Order=仅表头；nil Columns=全部列；显式空 Columns=每条记录零字段；重复行按给定顺序重复；非法列在启动前拒绝；非法行使任务失败且不产生目标或 `.part` 残留。

## 实际环境

- Windows 11 专业版 build 26300；Go go1.26.1。
- amd64/x86；合成快照、`t.TempDir` 和独立 `encoding/csv` 读取器，无数据库或前台依赖。

## 修复前与修复后

- 修复前：`TestC4StartFreezesOrderAndColumns` 在闸门后把 `[2,0]`/`[2,0]` 改成 `[1,0]`/`[1,0]`，实际 CSV 变成 `c1,c0 / b1,a1 / b0,a0`，命令退出 1。
- 修复后：同一输入导出冻结为 `c2,c0 / c2,a2 / c0,a0`；amd64/x86 `TestC4` 和 export 包全量均通过。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestC4' -count=1 -v   # before: 1
go test ./internal/core/export -run '^TestC4' -count=1 -v   # after amd64: 0
GOARCH=386 go test ./internal/core/export -run '^TestC4' -count=1 -v   # after 386: 0
go test ./internal/core/export -count=1   # 0
go vet ./internal/core/export   # 0
```

## DevTools 参考

参考 `8970b93` 的 `internal/ui/components/datagrid_filter.go:VisibleDataIndices`：跨边界交回视图顺序时必须复制底层置换，不能把内部缓冲交给异步消费者。OpsTool 已有 `View.Rows()` 原始行索引，C4 在导出入口应用同样的冻结原则；`internal/exportio/exportio.go:WriteAtomic` 的文件顺序留给 C5 核对。

## Codex 联调清单

- UI 的 `buildExportSnapshot` 已生成冻结快照和 `Order`；本次修复保证后台任务不会继续持有 UI 切片别名。
- 显式空 Columns 当前产生零字段空记录，属于既有 CSV 表达；C10 会用独立读取器进一步核对互操作，不在 C4 擅自改成拒绝。
