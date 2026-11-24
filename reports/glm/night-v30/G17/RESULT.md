# G17 · 请求响应截断与失败恢复 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G17-run.log

## 结论

慢响应/取消/非成功/二进制/截断各例，响应+大小+错误+重试+跨标签

## 命令与退出码

定向回归：`TestNV30G8FailureRecoveryPrompts` → exit 0。

（检查点前移。）
