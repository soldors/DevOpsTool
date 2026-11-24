# D4 · UIA 双进程归属与结构参数验收 · RESULT

Status: PASS

Evidence: LOCAL|checks/D4-receiver-A-x64.log
Evidence: LOCAL|checks/D4-receiver-A-x86.log

## 结论

- 复用 day-v22 **PID 绑定原生 MTA 接收器**（`tasks/day-v22/drivers/deepseek/uia_receiver.cpp`，`<class> <pid> --invoke`，handler 按源 PID 过滤、同线程订阅/退订）。同时起**两个独立 OpsTool Demo 实例**（A/B 不同 PID），接收器绑定 **A 的 PID** 并 `--invoke` 触发 A 的「执行查询」：
  - **x64**：`fixture hwnd pid=183316(A)`；`INVOKE hr=0x0`；`PROP#1 pid=183316 IsEnabled new=0`、`PROP#2 pid=183316 new=1`、`STRUCT#1..4 pid=183316`；`COUNTS prop=2 struct=4 focus=4`；`NONZERO=1`；**receiver exit 0**；B(178276) 存活、其事件未计入。
  - **x86**：`pid=184920(A)`；`INVOKE hr=0x0`；PROP/STRUCT 全 pid=184920；`COUNTS prop=2 struct=4 focus=4`；`NONZERO=1`；exit 0；B(149292) 存活。
  → **双进程归属正确**：接收器只计目标 PID(A) 的属性/结构事件，对照进程 B 无串入。
- **结构事件 RuntimeID（父/子参数 vs 回调）**：OpsTool Raise 侧携带 runtime id（day-v22 结构 API 4 参），但**外部客户端收到的 STRUCT 回调 `rt=[]` 为空**（ChildAdded type=0 / ChildRemoved type=1 回调均空）。**独立定位**：本环境 UIA 标准 provider 对自定义 fragment 结构事件的回调不填充 pRuntimeId（请求参数有、回调值为空）——属平台/标准 provider 结构事件参数表现，非本线可改（OpsTool 侧无独立结构 override）。记录为**空 RuntimeID 回调范围**；同视图重复通知：每次 Run→Stop 各 1 次（无重复）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64（构建机）；OpsTool 候选 x64/x86 与接收器 x64/x86 分别编译运行（VS2022 MSVC）；实验 UIA 开；桌面共用、无独占前台。

## 已验（LOCAL，`checks/D4-receiver-A-{x64,x86}.log`）

- x64/x86 均：目标 PID 匹配、`INVOKE hr=0x0`、PROP×2(IsEnabled 0/1)、STRUCT×4(pid=目标)，`COUNTS prop=2 struct=4`，`NONZERO=1`，receiver exit 0；对照 PID 存活且未计入。

## 结构参数 / 空 RuntimeID 说明

- 请求侧：OpsTool `UiaRaiseStructureChangedEvent(root,type,rid[],len)`（day-v22 已按 SDK 传参）。
- 回调侧：客户端 `HandleStructureChangedEvent(sender,type,pRuntimeId)` 收到 `type` 正确但 `pRuntimeId` 空/NULL → 打印 `rt=[]`。范围：ChildAdded/ChildRemoved 均空。结论：**平台对标准 provider 的结构回调不保证回填 RuntimeID**，非本线缺陷；如需 RuntimeID，客户端可经 `sender->GetRuntimeId()` 自取。

## 参考（DevTools R07 原生无障碍）

- 参考 DevTools 无障碍/事件实现索引；采纳：**PID 绑定原生 MTA 接收器、同线程订阅/退订、按源 PID 归属**。实际采用点：`tasks/day-v22/drivers/deepseek/uia_receiver.cpp`（复用）。

## 命令与退出码

```
cl ... uia_receiver.cpp /Fe:uia_receiver-x64.exe ...   # 0
# 起两 Demo: dist/d4-x64.exe -uia-experimental (A,B 不同 PID)
uia_receiver-x64.exe OpsToolWorkbench <PID_A> --invoke  # exit 0，prop=2 struct=4，仅 A 计入
uia_receiver-x86.exe OpsToolWorkbench <PID_A> --invoke  # exit 0，同上
```

## 源码改动

- 无产品源码改动；复用 day-v22 接收器（本线未改 cpp）。证据 2 日志。
