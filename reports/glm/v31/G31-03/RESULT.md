# G31-03 · SSH/SFTP 传输恢复与前台隔离驱动 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G31-03-full-suite.log
Evidence: INJECT|checks/G31-03-full-suite.log

## 结论（SSH/SFTP 传输恢复 + 前台隔离驱动）

- **传输恢复**：CloseConns 中途断连 → failed → 重连重试哈希一致（新 TransferID）。
- **前台隔离**：四级检查（可见/PID/owner/挂起）+ 拒绝分支零输入 + 跨 PID 双进程同名窗。
- **信任/断线**：指纹变更阻断 + 人工核验恢复 + 代次守卫。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV31G3|TestNV31G7' -v` → exit 0。
