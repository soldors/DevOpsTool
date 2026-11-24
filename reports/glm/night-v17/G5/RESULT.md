# G5 · 审计存储故障与界面恢复 · RESULT

Status: PASS

Evidence: LOCAL|checks/G5-run.log

## 结论

真实文件系统故障注入 + 全周期恢复（当前机隔离 TempDir）：

- **占用路径**：文件冒充审计目录 → initLive 报错、不挂载 live，SSH 门禁态仍可绘制（就地反馈不 panic）。
- **真实 API 回环事件落审计**：两条 live API 回环（httptest）各落一条 `http-request/succeeded` 审计记录，ID 与 RefID 独立（相同终态不重复：每 RefID 恰 1 条）。
- **暂不可写故障**：history.jsonl 置只读（0444）→ 重开 initLive 失败，人可读错误 `audit.open: storage: 无法打开历史文件`，不挂载。
- **恢复重开**：解除只读（0644）→ 重开成功，前次 2 条已提交记录完整重载（ID 逐一核对）；新事件追加恰 1 条（命中 3、记录 3），全部 ID 无重复。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G5AuditStorageFailure' -v` → exit 0（见证据日志）。

## 观察值

- 只读属性阻断 O_WRONLY|O_APPEND 打开（Windows 语义），错误经 core.ErrStorage 包装为人可读文案。
- 恢复后审计计数精确：2（前次）+ 1（新事件）= 3，零重复。

## 补测条件

轮转边界（10MB defaultMaxBytes）由既有 audit rotation_regression_test 覆盖；SSH/SFTP 审计行由 audit 包 ssh_sftp_test 覆盖，本项验收件（故障/恢复/不丢/不重）已全取证。
