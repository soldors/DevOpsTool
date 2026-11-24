# G3 · 原生关窗时多个模块资源回收 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G3-inject-run.log
Evidence: LOCAL|checks/G3-driver.log
Evidence: LOOPBACK|checks/G3-fixture.log

## 真实层（LOCAL + LOOPBACK，真机驱动）

- 真实应用 `-live` + fxtest 回环 SSH（预确认信任）：主机行点击 → 连接 → `已连接 ops@127.0.0.1:xxxx`（03-connected.png，多次运行端口随机均成功）。
- **WM_CLOSE（= 顶栏 X / Alt+F4 系统路径）**：PostMessage 0x0010 → **进程 215-235ms 内退出，ExitCode=0**（driver.log：pid、exited=True）。
- **服务端计数**：夹具记录 SSH 会话数回收后归 0（ActiveSessions 0）、SFTP 子系统请求 1、认证 3（G3-fixture.log）——真实 SSH 会话在关窗路径中被回收断开。
- **重开校验**：同数据目录以 audit 模块重启，窗口与审计页正常渲染（05-reopened-audit.png）。

## 注入层（逐函数回收证据）

`TestNV18G3SlowAPICancelOnClose`：慢 API 送达中（30s handler 已 started）→ 调用真实关窗回收函数 `cancelWindowWork()`（WM_DESTROY 路径）→ 运行表条目清空、慢请求上下文取消（0 完成）、`app.api.pending=false`、逐会话 `cancelSSHWork` 语义沿用 night-v14 G3 真进程回归（句柄恒定）。

## 未完成 → PARTIAL

关窗时**挂起中的慢传输**构造不稳定：原生另存为在共享桌面下多数瞬间自动返回（无法点到下载按钮前的目录列举偶发不回投）；且真机驱动期间捕获到用户前台窗口（报表设计器，03b 截图）——按"共用授权桌面错开"规则停用前台驱动。

## 补测条件

独占桌面复跑 `checks/G3-driver-script.ps1`（含后置 stall 协议：抽屉列表确认后写 stall-on → 新子系统请求挂起 → 下载 pending → WM_CLOSE → 退出码/会话计数/重开）。

（证据补遗：driver.log/fixture-run.log 更名对齐 Evidence 引用。）
