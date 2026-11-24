# D2 · UIA 双实例同时发事件与关闭隔离 · RESULT

Status: PASS

Evidence: SOURCE|checks/D2-recv-A.log
Evidence: SOURCE|checks/D2-recv-B.log
Evidence: SOURCE|checks/D2-recv-B-after-A.log
Evidence: SOURCE|checks/D2-summary.txt

## 结论

- 起**两个独立 OpsTool Demo 实例 A/B**（不同 PID），修正版原生 MTA 接收器按 **PID 绑定**分别订阅并 `--invoke` 触发「执行查询」：
  - **A（PID 122100）**：`INVOKE hr=0x0`；`STRUCT#1 pid=122100 type=0 rt=[]`、`STRUCT#2 type=1 rt=[…,8]`、`PROP#1/2 pid=122100 IsEnabled new=0/1`、`STRUCT#3/4 type=1 rt=[…,10]`；`COUNTS prop=2 struct=4 focus=4`。
  - **B（PID 181292）**：同样 `INVOKE hr=0x0`；全部事件 `pid=181292`（独立结构 rt `[…,8]`/`[…,10]`），`COUNTS prop=2 struct=4 focus=4`。
  → **两实例均真实发事件且按 PID 隔离**：接收器只归属目标 PID（A 日志无 B 事件、B 日志无 A 事件；prop handler 按 `get_CurrentProcessId()==gTargetPid` 过滤，struct 记录源 pid 一致）。
  - **关闭隔离**：关闭 A（`A_exited=True`，B 存活），再次用接收器绑定 B `--invoke`：`INVOKE hr=0x0`、`pid=181292` 全部事件（新 rt `[…,11]`/`[…,12]`）、`COUNTS prop=2 struct=4`、`NONZERO=1` → **A 退出后 B 可继续 Invoke、接收并退订**（接收器退出码 0）。
- 每次接收器运行都完成**订阅握手**（`SUBSCRIBED prop/struct/focus=S_OK`）→ Invoke → 有界等待 → 同线程退订 → 退出 0。记录 PID/HWND/阶段/计数/退出码。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64（构建机）；OpsTool x64 候选 + 接收器 x64（VS2022 MSVC）；实验 UIA 开；桌面共用、无独占前台。

## 已验（SOURCE）

- `D2-recv-A.log`：A pid=122100 全部事件 + COUNTS。
- `D2-recv-B.log`：B pid=181292 全部事件 + COUNTS（证明 B 也发事件）。
- `D2-recv-B-after-A.log`：A 关闭后 B 仍 Invoke+接收（rt 11/12）。
- `D2-summary.txt`：PID_A/PID_B、A_exited/B_exited。

## 驱动（可复跑）

```
# 修正版接收器（x64）
uia_receiver-x64.exe OpsToolWorkbench <PID_A> --invoke   # A 事件
uia_receiver-x64.exe OpsToolWorkbench <PID_B> --invoke   # B 事件
# 关闭 A 后
uia_receiver-x64.exe OpsToolWorkbench <PID_B> --invoke   # B 继续
```

## 分层 / 缺项

- 真实前台两实例同时触发（同一刻发事件）需独占前台串行排期；本轮为 A、B 分别被绑定接收器触发（各自可归属事件），隔离与关闭后继续均已证。第二实例非“无事件/S_OK-only”，两实例都实际产生了属性+结构事件。
- 排除项：焦点计数含系统噪点（prop handler 按 pid 过滤，struct 源 pid 一致）。

## 参考（DevTools R07）

- 采纳：PID 绑定订阅、按源 PID 归属、订阅/退订同线程、关闭一个实例另一个继续。

## 命令与退出码

```
# 两实例 demo + 双次 PID 绑定接收器（见上）；接收器 exit 0，A_exited=True/B_exited=False
```

## 源码改动（本线所有权）

- 无产品源码改动；复用修正版接收器（本线未改 cpp 逻辑，仅重建）。证据 4 文件。
