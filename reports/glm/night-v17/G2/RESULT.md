# G2 · SSH 双会话指纹确认归属 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G2-run.log

## 结论

双 fxtest 回环 SSH 主机（两把独立主机密钥）真实首次信任流程：

- **两个 SessionID**：指纹卡归属 session=1（h1）/ session=2（h2），切标签连接时归属让渡（inspectAndPrompt 守卫），互不串绑。
- **主机指纹安全摘要**：指纹卡展示真实 `SHA256:5EVnOIZW…`（fxtest ed25519 主机密钥摘要）与算法 `ssh-ed25519`；确认后 trust store 读回摘要一致。
- **确认前认证次数**：两台服务器 AuthAttempts 均为 0（指纹探查走 keyscan，不认证）；接受会话 1 后 auth=1，被拒会话 2 保持 0。
- **每个终态**：拒绝 → 断开、trust store 无记录、零认证；接受 → sshConnected、TrustConfirmed、记录与服务器指纹一致。
- **变更阻断**：srv0.RotateKey() 真实轮换密钥后重连 → changed 卡（无就地接受入口），confirmHostKey 不关闭弹层，trust store 保持旧摘要，reject 关闭（还原）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G2DualSessionFingerprint' -v` → exit 0（见证据日志）。

## 观察值

- 确认前 srv0/srv1 认证次数 0/0；确认后 1/0。
- 信任记录指纹 = 服务器真实 SHA256 摘要；变更阻断后存储未被更新。

## 补测条件

无（回环主机、真实密钥、真实认证计数均已覆盖；仅终端按键实拍属 night-v14 G3 既有前台缺项，不属本项验收件）。
