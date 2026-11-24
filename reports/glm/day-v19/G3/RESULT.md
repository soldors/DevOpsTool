# G3 · 真实进程关窗与挂起传输 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G3-run.log
Evidence: LOCAL|checks/G3-close-attempt.txt

## 层级说明

- **INJECT（逐函数回收）**：慢 API 送达中 → 真实关窗回收函数 cancelWindowWork() → 运行表清空、上下文取消（0 完成）、pending 撤下；逐会话 cancelSSHWork 语义沿用 day-v18 真进程回归（句柄恒定）。
- **LOCAL**：真实进程 WM_CLOSE 关窗（day-v18 G3 实测：退出码 0、SSH 会话归零、重开审计正常）需前台；本会话锁屏（G1 08C 截图）不可复测。顶栏/键盘关闭比较未执行。

## 未完成 → PARTIAL

真实进程关窗（系统关闭消息 vs 顶栏/键盘）在锁屏下不可用。补测：独占桌面复用 day-v18 G3 驱动（含后置 stall 协议）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV19G3SlowAPICancelOnClose' -v` → exit 0。

（检查点前移：独立提交。）
