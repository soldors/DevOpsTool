# C34-04 · INTEGRATION
- 新增 `internal/core/export/prepare.go` 与 `v34_prepare_test.go`、`v34_export_flow_test.go`。
- 修改 `internal/core/export/export.go` 的 `freezeRequest`（深拷贝快照）。
- 未改 CSV 格式、原子提交、取消保旧与临时文件合同。
- 跨线：DeepSeek UI 导出对话框可用 `Prepare` 先出确认信息，失败按 `ClassifyTarget` 分类提示。
