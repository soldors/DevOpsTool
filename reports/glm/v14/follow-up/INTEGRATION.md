# follow-up · 集成契约
## 文件
- `follow_up_audit_windows_test.go` 新增：3 回环/磁盘回归
## 接线核对
- 四处入口（apiURLEditAt/apiURLKeyDown/downloadDialogTarget/cancelWindowWork）均已接通。
- saveDialogHook 2 行补丁不再需要——`downloadDialogTarget` 已由集成版提供注入点。
## 复验
`go test ./cmd/opstool/ -run "TestFollowUp" -v`
