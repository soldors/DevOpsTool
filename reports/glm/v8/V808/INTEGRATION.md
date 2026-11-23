# V808 · 集成契约

## 文件
- `ui_v8_modules_trace_audit_windows_test.go`：V806/V808 回归（共享文件，本包贡献 V808 部分）
- `reports/glm/v8/V808/**`

## 接线
- 真实鼠标打开表单 = chrome popup 层（共享）；无新增动作。
- conn-save demo validate（V608 G374 清单沿用）。

## 复验
`go test ./cmd/opstool/ -run "TestV808|TestV708" -v`
