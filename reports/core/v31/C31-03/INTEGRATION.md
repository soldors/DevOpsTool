# C31-03 INTEGRATION · 结果视图与性能接线

## Core 变更面

- 生产代码零改动；`internal/core/result/view.go` 的现有 API 与冻结语义不变。
- 新增 `internal/core/result/v31_result_test.go`、`v31_performance_test.go`、`v31_integration_test.go`。
- 新增 `internal/adapters/postgres/v31_result_live_test.go`、`v31_preview_test.go`。
- 证据与交接位于 `reports/core/v31/C31-03/`。

## 兼容性与影响

- `SortKey`、`Filter`、`CompareCells`、`MatchCell`、`RowID`、`Page`、`Rows`、`Reset` 均保持原签名。
- 既有 UI 可继续传列位置、操作符和字符串值；不需要迁移存储格式。
- 新测试不改变运行期全局状态、依赖、构建配置或窗口过程。
- 生产二进制与 C31-02 SHA 相同，印证本包只有测试和证据变化。

## DeepSeek 接线

1. 使用 `checks/C3249-ui-input-types.md` 的零基 `column + TypeName`，重复列名按位置区分。
2. 数值值保留字符串，禁止经 float64 往返；时间值传数据库/ISO 文本。
3. 选中项保存 RowID；筛选后通过 `RowIndexOf` 判断是否仍可见。
4. 清空排序时 Reset 视图；不要只改显示顺序而保留旧筛选子集。
5. 不要求改动公共输入路由或全局状态；如需这些变更交 Codex。

## Codex 合并与回归

- 直接合并本线测试与报告，不涉及共享线冲突。
- 合并后复跑 `TestV31C31Result`、`TestV31C31Performance`、`TestV31C31Integration` 和 PG live 矩阵。
- 时间排序重复解析的分配热点已在 FINAL 记录；后续优化必须同时提交同数据前后基准、语义摘要和属性测试。
- C31-04 的 CSV 并发/故障测试应继续复用本包 C3230、C3242、C3244 的冻结顺序与独立回读用例。

## 验收状态

- `status.ps1 -Package C31-03 -RequireCheckpoint`：50/50 PASS。
- 全 Core/PostgreSQL：547 个命名测试/子测试通过，vet 无输出，live 标签编译通过。
- Windows amd64/386 构建成功；未声明桌面运行期冒烟或真实辅助技术验证。
- 包末 `-RequireComplete` 在 `v31-C31-03-end` 建立后执行。
