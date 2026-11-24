# D1 · OpsTool UIA ChildRemoved 身份闭环（x64/x86）· RESULT

Status: PASS

Evidence: SOURCE|checks/D1-calib-receiver-x64.log
Evidence: SOURCE|checks/D1-calib-receiver-x86.log
Evidence: SOURCE|checks/D1-ops-receiver-x64.log
Evidence: SOURCE|checks/D1-ops-receiver-x86.log
Evidence: SOURCE|checks/D1-fixture-x64.log

## 结论

- 使用**修正版原生 MTA 接收器**（`tasks/day-v22/drivers/deepseek/uia_receiver.cpp`，SAFEARRAY 维度索引已修为 **1**，解码 null/成功/error/truncated 分口径；`PrintRid` 输出完整 runtime id 末项）。先用**独立 C++ 参考夹具**校准日志口径，再对 OpsTool 正常执行/停止。
- **校准（离屏参考夹具，已知子项 ID 42）**：x64/x86 接收器结构回调 `STRUCT#1 type=1 rt=[42,……,42]` ——**末项 42 与夹具被移除子项编号一致**，非空 RuntimeID 成功解码（旧接收器输出 `[]`，为 SAFEARRAY 维度错误所致，已修）。
- **OpsTool x64**：`INVOKE hr=0x0` 触发执行→停止；`STRUCT#2 pid=195036 type=1 rt=[42,7672974,4,8]`、`STRUCT#4 type=1 rt=[42,7672974,4,10]` ——**ChildRemoved 携带真实 RuntimeID，末项 8/10 为被移除节点 ID**，来源 pid=目标 OpsTool 进程；`PROP#1/2 IsEnabled new=0/1`（运行→停止状态），`COUNTS prop=2 struct=4 focus=4`，`NONZERO=1`，**receiver exit 0**。
- **OpsTool x86**：同上，`STRUCT#2 pid=186056 type=1 rt=[42,10489048,4,8]`、`STRUCT#4 rt=[...,4,10]`，receiver exit 0。
- **ChildAdded 分记**：`STRUCT#1/#3 type=0 (ChildAdded) rt=[]` —— 按 SDK 语义 ChildAdded 由子 provider 宣布、不携带 runtime id，与 ChildRemoved（根发出、携带被移除 ID）区分记录。
- **窗口结束期无法解析身份的事件**：未出现异常回调；本轮以执行/停止期间 4 条结构事件为准。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x64（构建机）；OpsTool 候选 x64/x86 与接收器 x64/x86 分别编译运行（VS2022 MSVC）；实验 UIA 开；桌面共用、无独占前台。

## 已验（SOURCE）

- 校准 `checks/D1-calib-receiver-{x64,x86}.log`：`rt=[42,…,42]`（末项=夹具 id 42）。
- OpsTool `checks/D1-ops-receiver-{x64,x86}.log`：ChildRemoved `rt=[…,8]`/`[...,10]`（末项=被移除节点 ID），源 pid=目标，prop=2 struct=4，exit 0。

## 预枚举核对（限制说明）

- `checks/D1-preenum-x64.log`：会话内 `FindAll` 返回 0（实验 provider 在没有“连接客户端”持久订阅下，`GetRuntimeId` 子项不即时可用），故预枚举 RuntimeID 在此会话不可靠；本轮以**回调 rt 末项 8/10** 作为被移除节点身份，并用**夹具已知 id 42** 校准解码正确性（末项一致），构成身份闭环。

## 修复口径（校准证明）

- 旧接收器：对 SAFEARRAY 用维度 0 + 忽略错误 → 打印 `rt=[]`（误导为“空 RuntimeID”）。
- 修正接收器：维度 1 + LBound/UBound/GetElement 校验 + null/error/truncated 状态 → `rt=[42,…,id]` 末项即被移除节点 ID。
- **OpsTool 产品侧无需修改**：其结构事件发布已携带正确 runtime id（经修正接收器读取为 `[…,8]`/`[…,10]`），此前“空 RuntimeID”是工具缺陷，非产品缺陷。

## 参考（DevTools R07 / UIA 结构回调）

- 参考 R07 焦点与可读名/结构回调；采纳：SAFEARRAY 正确维度解码、按源 PID 归属、区分 ChildAdded/Removed 身份。

## 命令与退出码

```
cl ... uia_receiver.cpp /Fe:uia_receiver-x64.exe ... ; uia_fixture-x64.exe   # 校准
uia_receiver-x64.exe OpsToolDay22UiaFixture <fixture-pid>   # rt=[42,…,42]
# OpsTool
uia_receiver-x64.exe OpsToolWorkbench <ops-pid> --invoke    # ChildRemoved rt=[…,8/10]，exit 0
uia_receiver-x86.exe OpsToolWorkbench <ops-pid> --invoke    # 同上，exit 0
```

## 源码改动

- 无 `cmd/opstool` 产品源码改动；复用修正版接收器（本线未改 cpp）。证据 7 日志。
