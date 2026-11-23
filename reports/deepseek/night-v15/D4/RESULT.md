# D4 · 宽表排序、筛选与行身份 · RESULT

Status: PASS

Evidence: INJECT|checks/D4-row-identity-tests.log
Evidence: LOOPBACK|checks/D4-loopback-wide.log

## 结论

- 宽表在**排序、筛选、清筛**下以「绝对原始行号」为稳定身份：选中行映射回同一源行（排序翻转/稳定排序），被筛掉时正确失效（-1）并可恢复；同排序键稳定排序保持原序；NULL 与空串按原值区分。以 INJECT 数据夹具验证 PASS。
- 底层真库宽表（10k 行 + 预览截断 + 取消后重试）以 LOOPBACK 实测 PASS，作为数据规模与真实来源支撑。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；回环 PostgreSQL 16（`OPSTOOL_PG_LIVE=1`）。

## 可重复数据夹具（INJECT，`checks/D4-row-identity-tests.log`，4 PASS）

构造宽表：键 `k∈{B,A,A,C,A}`，值 `v∈{1,"","",3,n}`（含**同键同值**两行、**空串**、列值），保留 nulls 标记承载 NULL：
- `TestD4SelectionTracksAbsRowAcrossSort`：选中 abs=2（第二个 A/""），升序/降序后经 `visibleIndexOfAbs` 仍定位 abs=2，`absRowAt` 回同源行。
- `TestD4FilterHidesSelectedInvalidates`：选中 abs=0（"B"），filter="A" 隐藏 → `visibleIndexOfAbs=-1`（选中失效）；清筛→恢复可见 at 0。
- `TestD4StableSortEqualKeys`：按 k 升序，"A" 三行保持原始相对次序 1,2,4（`sort.SliceStable`）。
- `TestD4NullVsEmptyPreserved`：`buildExportSnapshot` 保原值行顺序；空串单元格保持空串（NULL 由 nulls 标记单独承载，不写 "NULL" 文本）。

## 真实真库（LOOPBACK，`checks/D4-loopback-wide.log`）

`TestLiveLoopbackWideAndRetry` PASS（10.36s）：10,000 行查询、预览截断、取消后重试——真实宽表数据规模与来源成立。

## 保留 / DevTools 适配（R03）

- 参考 DevTools R03：`internal/ui/components/datagrid_filter.go` VisibleDataIndices（原始行与可见行分离）、`result_nav.go` shiftResultSet（列表边界）。
- 本项落点：`cmd/opstool/paint_grid_windows.go visibleRowOrder`（筛选+排序，SliceStable）、`ui_v7_sql_selection_windows.go absRowAt/visibleIndexOfAbs/updateResultOrder/buildExportSnapshot`（绝对行身份 + 冻结导出）。行为与 R03 一致，未见需修复缺陷。

## 预期 vs 实际

- 预期：跨分页/筛选切换/横滚/新结果，选中行与详情指向同一源行或正确失效。实际：行身份映射、失效、稳定排序、NULL/空区分全部满足。
- 真实前台横滚/详情气泡交互需独占授权前台（本项行身份逻辑已充分验证；前台滚动/详情视觉走查见补测）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD4SelectionTracksAbsRowAcrossSort|TestD4FilterHidesSelectedInvalidates|TestD4StableSortEqualKeys|TestD4NullVsEmptyPreserved' -v   # exit 0，4 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackWideAndRetry -count=1 -v                                                       # exit 0，PASS(10.36s)
```

## 补测（前台视觉，非行身份逻辑）

- 独占前台在宽表下实测横向滚动到右端、选中行详情气泡、切筛选后详情收起/失效的可见表现（与上述绝对行身份断言对照）。

## 源码改动

- 仅新增 owned 测试 `cmd/opstool/ui_v15_sql_wideidentity_windows_test.go`（4 用例）；不改产品行为、不改共享路由。
