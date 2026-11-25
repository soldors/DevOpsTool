# C3346 · 失败注入与恢复清单

| 注入点 | 失败终态 | 旧目标/临时文件 | 恢复 | 证据 |
| --- | --- | --- | --- | --- |
| 首行前取消 | canceled / ErrCanceled | 旧字节保持 / 0 | 新请求可重试 | `TestV31C31Stages/C3271` |
| 写入中取消 | canceled / ErrCanceled | 旧字节保持 / 0 | 新请求可重试 | `TestV31C31Stages/C3272` |
| Flush | failed / ErrStorage | 旧字节保持 / 0 | 同服务立即重试 | `TestV31C31Stages/C3273` |
| Sync | failed / ErrStorage | 旧字节保持 / 0 | 同服务立即重试 | `TestV31C31Stages/C3274` |
| Close | failed / ErrStorage | 旧字节保持 / 0 | 同服务立即重试 | `TestV31C31Stages/C3275`、`C3294` |
| 提交前超时 | failed / ErrTimeout | 旧字节保持 / 0 | 新请求可重试 | `TestV31C31Stages/C3276` |
| 提交后取消 | succeeded | 保留已提交新文件 / 0 | 不回滚 | `TestV31C31Stages/C3277` |
| Replace | failed / ErrStorage | 旧字节保持 / 0 | 同服务立即重试 | `TestV31C31EndToEnd/C3330` |
| 查询取消 | canceled / ErrCanceled | 不涉及目标文件 | 运行槽释放 | `TestV31C31RuntimeLive/C3311` |
| 查询超时 | timed-out / ErrTimeout | 不涉及目标文件 | 立即健康重试 | `TestV31C31RuntimeLive/C3312` |
| 后端终止 | 驱动连接错误 | 池不泄漏 | 新 PID 查询成功 | `TestV31C31RuntimeLive/C3318` |
| 会话退出导出 | canceled / ErrCanceled | 旧字节保持 / 0 | TransferID 独立 | `TestV31C31EndToEnd/C3326` |

C3330 本轮复跑 Flush/Sync/Close/Replace 的失败耗时约 0–2ms、重试约 3–4ms；耗时仅为本机合成小文件样本，不作为性能承诺。
