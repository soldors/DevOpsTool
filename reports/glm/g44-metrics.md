# G44 · 协议任务压测与资源回收测量

环境：Windows 11 x64，Go 1.26.1，回环 fxtest 夹具（真实 SSH/SFTP 协议）。
命令：`go test ./internal/adapters/ssh/ -run TestStress -v`

| 项目 | 周期 | 耗时 | 资源回落 |
| --- | --- | --- | --- |
| SSH 会话快速创建/关闭 | 20 | 57.6ms（均 2.9ms/次） | 管理器 0、服务端会话 0、连接 0 |
| SFTP 32MiB 下载快速取消 | 8 | 170.7ms | 终态各一次 canceled、临时残留 0、目标残留 0、连接 0 |
| SFTP 目录快速发起/取消 | 10 | 213.7ms（均 21.4ms/次） | 浏览残留 0 |

并发检测能力说明：项目基线 `CGO_ENABLED=0`，Go 竞态检测器（-race）需要 CGO，
不可用。实际采用的并发检查手段：
1. 终态唯一性断言（重复取消/并发关闭下每个 ID 恰一个终态）；
2. 资源计数回落断言（会话/连接/临时文件）；
3. 重复运行（`go test -count=3 ./internal/adapters/ssh/`）观察抖动。
