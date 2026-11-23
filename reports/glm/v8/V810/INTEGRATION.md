# V810 · 集成契约（G681–G710）

## 范围

- start `v8-V810-start`（= V808-end）→ end `v8-V810-end`；产品代码零改动。

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/ui_v8_modules_final_windows_test.go` | 新增：5 跨包终验回归 |
| `reports/glm/v8/V810/**` | CSV/FINAL/INTEGRATION/checks(4)/shots(10) |

## 安全合并顺序（G709）

1. V802（URL 光标模型 + urlCaret/urlView 字段）→ Codex 接线：api-url 点击传 relX、方向键/Delete 路由。
2. V804（回环 E2E）→ Codex：saveAnyFileDialog hook 2 行 + overwriteConfirmHook（可选）。
3. V806（复制摘要）→ Codex：`audit-copy-summary` dispatch case。
4. V710 遗留：WM_CLOSE → sshShutdownAll。
5. 每步后重跑：对应包 INTEGRATION「复验」+ 全量 go test ./... + 探针。

## 复验命令

```powershell
go test ./cmd/opstool/ -run "TestV802|TestV804|TestV806|TestV808|TestV810" -v
go test ./...
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
git diff --name-status --no-renames v8-V802-start...v8-V810-end -- cmd/opstool
```
