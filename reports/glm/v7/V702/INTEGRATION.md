# V702 · 集成契约（G411–G440）

## 范围

- start `v7-V702-start`（b6aea55）→ end `v7-V702-end`。

## 文件（`git diff --name-status v7-V702-start...HEAD -- cmd/opstool`）

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/app_windows.go` | +1 字段 `apiState.draftsByID map[string]*apiWorkingDraft` |
| `cmd/opstool/api_ops_windows.go` | selectAPIRequest/saveAPIRequest/addAPIRequest 重接线（显式保存语义） |
| `cmd/opstool/ui_v7_modules_api_draft_windows.go` | 新增：工作稿 stash/load/commit/purge |
| `cmd/opstool/ui_v7_modules_api_draft_windows_test.go` | 新增：11 回归 |
| `cmd/opstool/ui_v6_modules_api_edit_windows_test.go` | 更新 2 处语义断言（G263/G274：显式保存） |

## 关键语义变化（行为）

- **切换请求 = 保存/恢复工作稿**（按 ID），已保存 spec 在显式保存前不变。
- **保存成功 = 工作稿提交**（写入 spec + 清除工作稿）；失败保留工作稿。
- 语义更新已同步到本线既有测试（V602 G263/G274）。

## 共享接线申请（Codex）

1. `apiState.draftsByID` 字段随本包 diff 审阅（无其它共享改动）。
2. 无新增动作 ID；既有 api-* 动作语义不变。
3. 可选：URL 鼠标定位光标（共享输入路由，V602 G423 PARTIAL）。

## 复验顺序

```powershell
go test ./cmd/opstool/ -run "TestV702|TestV602" -v
go test ./...
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
```
