# D21 · UIA 双实例共同触发 · RESULT

Status: PASS

Evidence: SOURCE|checks/D21-x64.log
Evidence: SOURCE|checks/D21-x86.log

## 结论

- 两实例经**共同触发门**同步启动（`tasks/night-v30/drivers/deepseek/uia_receiver.cpp` `--barrier=<name>` 命名手动重置事件 + `d21_common_trigger.ps1` 驱动，本线 drivers）：
  - **x64**：A(PID 41352)/B(PID 41516) 均 `SUBSCRIBED`→`BARRIER_WAIT`，`BOTH_SUBSCRIBED_AND_WAITING=True`；`BARRIER_GO` **同为 tick 883093**；STRUCT#2 **同 tick 883234**；完整 RuntimeID 各异 `[42,528012,4,8]`/`[42,69326,4,8]`；`prop=2 struct=4`；两接收器 exit 0；**A 关闭后 B 仍活**(B_ALIVE=True)。
  - **x86**：同——BARRIER_GO tick 894140、STRUCT 894250 对齐、per-pid、exit 0、B 存活。
- 结论：两实例共同门放行、事件时间窗逐事件对齐、结构身份（RuntimeID）与焦点归属正确、关闭一个另一个隔离——满足 D21，按架构登记。

## 实际环境

- Windows 11 build 26300，x64 构建机；OpsTool x64/x86 候选 + 接收器 x64/x86（VS2022 /utf-8）；实验 UIA 开。

## 已验（SOURCE）

- `D21-x64.log`/`D21-x86.log`：共同门同 tick、事件对齐、per-pid、exit0、关闭隔离。

## 参考（R07 双实例/事件）

- 参考 R07 事件/双实例；采纳：命名门同步触发、逐事件 tick、PID 归属。

## 命令与退出码

```
cl /utf-8 ... uia_receiver.cpp /Fe:uia_receiver-x64.exe ...   # 0
pwsh -File tasks/night-v30/drivers/deepseek/d21_common_trigger.ps1 -Exe dist/n30-x64.exe -Receiver .../uia_receiver-x64.exe   # BOTH=True, BARRIER_GO same tick, exit0
```

## 源码改动（本线 drivers 所有权）

- 新增 `tasks/night-v30/drivers/deepseek/uia_receiver.cpp`（含 `--barrier` 共同门）、`d21_common_trigger.ps1`。
