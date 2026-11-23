# G5 · SSH/SFTP 双会话资源回收

## 状态：PASS
## 层级：LOOPBACK
## 证据
| 场景 | 层级 | 结果 |
| --- | --- | --- |
| 双并发下载同一文件 | LOOPBACK | PASS |
| 取消两个下载 | LOOPBACK | PASS |
| 取消后无目标文件 | LOOPBACK | PASS |
| 解除 stall 后重试成功 | LOOPBACK | PASS |
| 重试内容一致 | LOOPBACK | PASS |
