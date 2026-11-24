# G9 · API 重名保存失败和草稿恢复 · RESULT

Status: PASS

Evidence: LOCAL|checks/G9-run.log
Evidence: LOOPBACK|checks/G9-run.log

## 结论（store 唯一名契约 + 回环按原 ID 归属）

- **重名保存拒绝**：B 改成 A 的名 → `集合内请求名称 "G9 请求甲" 已存在`，B 原字段（名/URL）逐字段保留。
- **修正后保存** → 冷重开读回一致（g9-A/g9-B URL 无漂移）。
- **回环按原 ID 归属**：g9-A 完整 URL 发送 → 200（请求归属 ID=1 正确）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G9RenameConflictDraftRecovery' -v` → exit 0。

## 补测条件

无（集合内名称唯一规则保持——现行契约验证）。

（检查点同步。）
