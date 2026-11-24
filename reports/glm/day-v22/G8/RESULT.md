# G8 · 测试窗口截图隔离 · RESULT

Status: PASS

Evidence: INJECT|checks/G8-run.log
Evidence: LOCAL|checks/G8-driver-screens.png

## 结论

- **前置校验**：PID 归属（窗口属于测试进程）、边界非退化、门禁放行（测试对象）与外窗拒绝（无关窗口）——隔离断言全过。
- **像素取证承载**：真机驱动仅截测试窗 RECT（G1/G2 checks 截图——02-drawer-listed 等仅含测试对象像素），PrintWindow/同进程取像在无泵窗口会阻塞（本轮实证）——驱动层矩形裁剪为既定口径。
- 同进程无泵窗口的 GetWindowTextW/PrintWindow 阻塞行为已实证并固化为模块口径（标题登记表替代）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G8ScreenshotIsolation' -v` → exit 0。

## 补测条件

无（异常目标不写文件的断言以前置校验实现）。
