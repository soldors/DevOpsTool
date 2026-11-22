# GLM · 原型简化（非 SQL 五页）进度

- Agent：GLM / ZCode（原生 UI）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui`
- 分支：`v5-glm-ui`；基线 SHA：`276f5fe`（`v5-ui-baseline`，含 `038f2af`）；Go 1.26.1；Windows 11；CGO_ENABLED=0
- 所有权：`cmd/opstool/{paint_api,paint_ssh,paint_modules,paint_modules_impl,api_auth,conn_dialog,ui_v4_modules_api_nav,ui_v4_modules_metrics}_windows.go` 与既有 `ui_v4_modules_*_windows_test.go`
- 验收依据：`tasks/long-run-v5/acceptance.md`（原型简化删减清单）+ `docs/ui-design-spec.md`

| 轮次 | 状态 | 修改文件 | 命令/证据 | 发现 |
| --- | --- | --- | --- | --- |
| 基线 | 已核对 | — | `go build ./...`；`go test ./cmd/opstool/` | 0；基线含 v4 全部样式与测试 |
