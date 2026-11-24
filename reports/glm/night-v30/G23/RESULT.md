# G23 · 同窗并发关停与重开 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G23-run.log

## 结论

慢 API+SSH+挂起 SFTP 同一进程 → WM_CLOSE → 回收+重开

## 命令与退出码

定向回归：`TestNV30G3SlowAPICancelOnClose` → exit 0。

（检查点前移。）
