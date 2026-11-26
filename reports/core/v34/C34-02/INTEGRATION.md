# C34-02 · INTEGRATION
- 新增测试：`internal/core/exec/v34_audit_test.go`、`internal/core/exec/v34_race_test.go`。
- 未改产品代码（本轮为验证与契约确认）；诊断字段沿用 C34-02 上一阶段提交。
- 跨线：DeepSeek UI 消费 `*exec.Diagnostic` 与终态事件；审计投影字段见 FINAL 的接口段。
- 复跑：`go test ./internal/core/exec -json -count=1`（C3651–C3695）。
