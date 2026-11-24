# D1 · UIA 完整 ID 与双实例并发 · RESULT

Status: PASS

Evidence: SOURCE|checks/D1-ops-x64.log
Evidence: SOURCE|checks/D1-ops-x86.log
Evidence: SOURCE|checks/D1-concurrent-A.log
Evidence: SOURCE|checks/D1-concurrent-B.log

## 结论

- 复用**修正版原生 MTA 接收器**并**新增触发前 RuntimeID 预枚举**（`tasks/day-v22/drivers/deepseek/uia_receiver.cpp`，`--invoke` 时先枚举同一 PID/HWND 子节点完整 RuntimeID 快照，再 Invoke）：
  - **同一实例移除前后完整 RuntimeID 对照（x64）**：`PRE_ENUM pid=8616 rt=[42,459328,4,1..9]`（9 个虚拟节点 id 1-9）；触发后 `STRUCT#2 type=1(ChildRemoved) rt=[42,459328,4,8]`、`STRUCT#4 type=1 rt=[42,459328,4,10]`。**被移除 id 8 与预枚举中 item 8 精确一致**（完整 RuntimeID 前缀 `[42,459328,4]` 一致，末项=被移除节点 id）；id 10 为运行期间新增（执行→停止切换）后移除的节点。
  - **x86 同**：`PRE_ENUM rt=[42,263918,4,1..9]`；ChildRemoved `rt=[42,263918,4,8]`/`[…,4,10]`，末项 8 与预枚举 item 8 一致。
  - 两架构 `INVOKE hr=0x0`，`PROP IsEnabled new=0/1`，`COUNTS prop=2 struct=4`，接收器 exit 0。**同一实例完整 RuntimeID 闭环达成**（此前 day-v24 仅末端 id，无预枚举对照）。
- **双实例并发（A/B 同时触发）**：A(PID 33920) 与 B(PID 24304) 的接收器**并发运行**——A `[22:32:07.429..12.920]`、B `[22:32:07.434..12.920]`，**`TIME_OVERLAP=True`**；各自 `INVOKE hr=0x0`、`prop=2 struct=4`，事件源 pid **分别匹配**各自实例（A 日志全 pid=33920，B 全 pid=24304），RuntimeID 前缀各异（`[42,394988,4]` vs `[42,984820,4]`）。→ 两个进程均有实际回调、事件时间窗重叠、接收归属正确。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64（构建机）；OpsTool x64/x86 候选 + 接收器 x64/x86（VS2022 MSVC，`/utf-8` 编译）；实验 UIA 开；桌面共用、无独占前台。

## 已验（SOURCE）

- `D1-ops-x64.log`/`D1-ops-x86.log`：PRE_ENUM(1..9) + ChildRemoved 末项 8（+10），源 pid，prop=2/struct=4，exit 0。
- `D1-concurrent-A.log`/`D1-concurrent-B.log`：并发运行、TIME_OVERLAP=True、各自 pid 归属、prop=2/struct=4，exit 0。

## 校准（离屏参考夹具，承接前轮）

- 修正接收器对参考夹具（已知子项 42）解码 `rt=[42,…,42]`（末项=42）——证明 SAFEARRAY 维度(1)与 null/error 口径正确；本轮用于 OpsTool 的预枚举/回调同源解码。

## 修复口径

- 工具侧（本线 drivers）：预枚举依赖 SAFEARRAY 正确维度(1) 解码完整 RuntimeID；旧工具维度(0) 得空/错。
- **OpsTool 产品无缺陷**：其结构事件发布携带完整 runtime id（预枚举与回调前缀/末项一致）。

## 分层 / 缺项

- 前台真实焦点事件、窗口结束期无法解析身份的事件：需独占前台；本轮以执行/停止期结构+属性事件为准。
- 双实例“同一时刻精确同时”触发受进程调度影响；本轮以接收器并发运行 + 时间窗重叠（>5s 同时段）+ 各自真实回调证明并发隔离。

## 参考（DevTools R07 无障碍）

- 参考 R07 焦点/可读名/结构回调；采纳：SAFEARRAY 正确维度解码、PID 绑定并发接收、按源 PID 归属、触发前 RuntimeID 快照对照。

## 命令与退出码

```
cl /nologo /EHsc /std:c++17 /utf-8 /DUNICODE /D_UNICODE uia_receiver.cpp /Fe:uia_receiver-x64.exe ...   # 0
uia_receiver-x64.exe OpsToolWorkbench <ops-pid> --invoke   # PRE_ENUM + ChildRemoved 末项匹配，exit 0
# 并发：起 A、B 两实例，各自 uia_receiver OpsToolWorkbench <pidA/B> --invoke 同时运行（TIME_OVERLAP=True）
```

## 源码改动（本线所有权 `tasks/day-v22/drivers/deepseek/*.cpp`）

- `uia_receiver.cpp`：新增触发前 RuntimeID 预枚举输出（`--invoke` 先 PRE_ENUM 后 INVOKE）。无 `cmd/opstool` 产品源码改动。证据 4 日志。
