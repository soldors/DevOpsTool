# D22 · UIA 双实例共同触发 · RESULT

Status: PASS

Evidence: SOURCE|checks/D22-x64.log
Evidence: SOURCE|checks/D22-x86.log

## 结论

- **共同触发门实现**：接收器新增 `--barrier=<name>`（`tasks/day-v28/drivers/deepseek/uia_receiver.cpp`，本线 drivers），订阅确认(`SUBSCRIBED`)后打开同一**命名手动重置事件**并 `WaitForSingleObject`（`BARRIER_WAIT`），驱动在两实例均就绪后 `SetEvent` 一次放行，两进程同一 tick 继续(`BARRIER_GO`)。
- **x64**：A(PID 82604)/B(PID 82068) 均 `SUBSCRIBED`→`BARRIER_WAIT`(A@11777453,B@11780453)；`BOTH_SUBSCRIBED_AND_WAITING=True`；**`BARRIER_GO` 同为 tick 11780515**；随后 STRUCT 事件**每 tick 完全对齐**（A#1=B#1=11780546、A#2=B#2=11780562 …），完整 RuntimeID 各自 `[42,330476,4,…]` / `[42,2294448,4,…]`，`prop=2 struct=4`，两接收器 exit 0，**A 关闭后 B 仍活**(B_ALIVE_AFTER_A_CLOSE=True)。
- **x86**：同——`BARRIER_GO` 同 tick 11798062，STRUCT 对齐 tick，per-pid，exit 0，B 存活。
- 结论：两实例**同一触发门**放行、事件时间窗逐事件对齐、按 PID 归属正确、关闭一个另一个继续——满足 D22 双实例共同触发隔离。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64 构建机；OpsTool x64/x86 候选 + 接收器 x64/x86（VS2022 `/utf-8`）；实验 UIA 开；桌面共用。

## 已验（SOURCE）

- `D22-x64.log`/`D22-x86.log`：共同门(BARRIER_GO 同 tick)、逐事件 tick 对齐、per-pid、prop=2/struct=4、exit 0、关闭一个另一个继续。

## 共同触发口径

- 命名手动重置事件 `D22Gate_<guid>`：两接收器 `OpenEventW` + `WaitForSingleObject`；驱动确认两者 `BARRIER_WAIT` 后 `SetEvent` → 同时放行。tick 为系统 `GetTickCount64` 单调，跨进程可比。

## 参考（R07 无障碍/事件）

- 参考 R07 事件触发/双实例；采纳：共同门同步触发、逐事件 tick、PID 归属、关闭隔离。

## 命令与退出码

```
cl /utf-8 ... uia_receiver.cpp (day-v28 copy) /Fe:uia_receiver-x64.exe ...
pwsh -File tasks/day-v28/drivers/deepseek/d22_common_trigger.ps1 -Exe dist/d22-x64.exe -Receiver .../uia_receiver-x64.exe   # BOTH_WAITING=True, BARRIER_GO same tick, exit 0
```

## 源码改动（本线 drivers 所有权）

- `tasks/day-v28/drivers/deepseek/uia_receiver.cpp`：新增 `--barrier=<name>` 共同触发门（BARRIER_WAIT/GO）。
- 新增 `tasks/day-v28/drivers/deepseek/d22_common_trigger.ps1`。证据 2 日志。

