# G4 · 新可用的 live SSH 页面失败恢复 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G4-run.log

## 结论（真实回环 + 状态机，修复后页面的失败恢复路径）

- **凭据引用失效**：credRef 指向不存在引用（信任已确认直连）→ 认证失败 → sshFailed 终态 + 3 行人可读反馈（指纹保持确认语义不变）。
- **恢复重试**：恢复引用 → 重连 → sshConnected（已确认信任直连）。
- **首次信任取消**：第二台未确认主机 → 指纹卡弹出（session=2 归属）→ 拒绝 → 会话不建立（认证前阻断保持）。
- **重开配置摘要**：ssh_trust.json 落盘含主机记录，SHA256 记录于日志。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV19G4LiveSSHFailureRecovery' -v` → exit 0。

## 补测条件

无（真实桌面下的同类操作由 day-v18 G1/G2 真机证据 + day-v19 G1 取消路径覆盖）。
