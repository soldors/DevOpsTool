# D4 · UIA 双实例逐事件时序 · RESULT

Status: PASS

Evidence: SOURCE|checks/D4-A-x64.log
Evidence: SOURCE|checks/D4-B-x64.log
Evidence: SOURCE|checks/D4-A-x86.log
Evidence: SOURCE|checks/D4-B-x86.log

## 结论

- 用**主线接收器（含 `tick_ms`，系统单调时钟 `GetTickCount64`）**让两个 OpsTool 实例 A/B 各自订阅确认（`SUBSCRIBED`）后并发 `--invoke` 触发；逐条记录原始 PID、完整 RuntimeID、事件类型和 **tick_ms 时间戳**，两实例 tick 在同一机器单调时间轴上可直接比较：
  - **x64**：A(PID 41904) STRUCT tick=`3437312,3437328,3437421,3437421`；B(PID 41036) STRUCT tick=`3437312,3437328,3437437,3437437`。→ **事件区间重叠**（A:3437312–3437421 ⊂ B:3437312–3437437），同一时段两进程均在发事件。
  - **x86**：A(PID 42180) tick=`3453937,3453953,3454062,3454062`；B(PID 27972) tick=`3453984,3453984,3454109,3454109`。→ **重叠区间 3453984–3454062**。
  - 两架构均：`INVOKE hr=0x0`、`PRE_ENUM` 完整 RuntimeID（`[42,…,1..9]`）、`ChildRemoved rt=[…,8]/[…,10]` 源 pid 各归属、`COUNTS prop=2 struct=4`、**接收器 exit 0**。
- 结论：**双实例在共同触发点并发，逐事件时间戳证明实际回调区间重叠**，且按 PID 归属正确（A 日志全 pid=41904/42180，B 全 pid=41036/27972）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64（构建机）；OpsTool x64/x86 候选 + 修正版接收器 x64/x86（VS2022 MSVC `/utf-8`）；实验 UIA 开；桌面共用、无独占前台。

## 已验（SOURCE）

- `D4-{A,B}-x64.log`：tick 区间重叠、per-pid、prop=2/struct=4、exit 0。
- `D4-{A,B}-x86.log`：同上，重叠 3453984–3454062。

## 时序口径

- 触发：两接收器各自 `SUBSCRIBED` 后立即 `--invoke`（近同时启动进程 → 共同触发点）；`tick_ms` 为系统单调时钟，跨进程可比。逐条 STRUCT 事件带 tick，PROP 计数一致。
- 同机单调轴证明区间重叠，避开跨机时钟不同步。

## 缺什么 / 补测

- 「同一屏障事件精确同时触发」可用命名事件做共同 GO（当前以近同时启动近似）；前台真实焦点事件需独占前台。本轮逐事件时间戳重叠 + 按 PID 归属已证并发隔离。

## 参考（DevTools R07 无障碍）

- 参考 R07 焦点/事件；采纳：单调 tick 逐事件时间戳、完整 RuntimeID、PID 归属。实际采用点：`tasks/day-v22/drivers/deepseek/uia_receiver.cpp`（tick_ms + PRE_ENUM）。

## 命令与退出码

```
cl /utf-8 ... uia_receiver.cpp /Fe:uia_receiver-x64.exe ...
# 起 A/B 两 demo；各自 uia_receiver OpsToolWorkbench <pidA/B> --invoke 并发 → tick 区间重叠，exit 0
```

## 源码改动

- 无产品源码改动（复用 day-v25 接收器 tick_ms；本线未改 cpp）。证据 4 日志。
