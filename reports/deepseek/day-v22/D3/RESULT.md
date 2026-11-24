# D3 · 定位 OpsTool 事件断点并最小修复 · RESULT

Status: PASS

Evidence: SOURCE|checks/D3-receiver-ops-x64.log
Evidence: SOURCE|checks/D3-receiver-ops-x86.log

## 结论

- 在 D1/D2 已建立**原生接收器对可控测试窗结构回调阳性**后，用**同一原生 C++ MTA 接收器**（D1）在同会话外部订阅 **OpsTool**（`-uia-experimental`，class=`OpsToolWorkbench`），并经 `--invoke` 触发「执行查询」按钮引发运行/停止状态变化：
  - **x64**：`INVOKED run button` → `PROP#1 pid=159460 IsEnabled new=0`、`PROP#2 pid=159460 IsEnabled new=1`、`STRUCT#1..4 pid=159460 type=0/1`、`FOCUS` pid=159460；`COUNTS prop=2 struct=4 focus=13`；`NONZERO_PROP_OR_STRUCT=1`；**receiver exit 0**。
  - **x86**：`PROP#1 IsEnabled new=0`、`PROP#2 IsEnabled new=1`、`STRUCT#1..4`、源 pid=OpsTool；`COUNTS prop=2 struct=4 focus=5`；`NONZERO=1`；receiver exit 0。
- **断点定位结论：OpsTool 侧无事件断点，无需产品修复。** 分层核对：provider 激活=OK（WM_GETOBJECT 返回 root）、监听门禁=OK（Raise S_OK 且客户端实收）、发布快照=OK（IsEnabled 新旧值正确 new=0/new=1）、Raise 结果=OK、外部回调=OK（属性+结构+焦点均达）。此前 day-v21「客户端接收 0」的**真正断点在客户端 harness（PowerShell STA 路径）**，非 OpsTool 产品代码；原生 MTA 接收器即收到全部类型。
- 触发前查询（isEnabled 初值 1）、新值（0→1 往返）、去重（各 1 次）均核对；退出码列入（receiver exit 0）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x64（构建机）；OpsTool 候选 x64/x86 与接收器 x64/x86 分别编译运行；实验 UIA 开；桌面共用、无独占前台。

## 已验（SOURCE，`checks/D3-receiver-ops-{x64,x86}.log`）

- x64：`SUBSCRIBED prop=0 struct=0 focus=0`；`INVOKED run button`；`PROP#1 IsEnabled new=0`、`PROP#2 IsEnabled new=1`；`STRUCT ×4`；源 pid=159460；`COUNTS prop=2 struct=4 focus=13`；`NONZERO=1`；exit 0。
- x86：同结构，源 pid=175176；`COUNTS prop=2 struct=4 focus=5`；`NONZERO=1`；exit 0。

## 分层时间线（x64）

1. receiver `ElementFromHandle(OpsToolWorkbench)` → 旧值查询（root name、child enabled=1）。
2. `SUBSCRIBED prop/struct/focus = S_OK`。
3. `INVOKED run button`（外部 Invoke 执行查询）。
4. OpsTool 运行→停止：`PROP IsEnabled new=0` + `STRUCT`；停止→就绪：`PROP IsEnabled new=1` + `STRUCT`；`FOCUS` 随 pid=159460。
5. `COUNTS` 汇总，`Remove*` 同线程移除，`EXIT`。

## 产品修复

- **无需修复**：OpsTool 事件发布/投递链路两端（provider Raise + 外部 MTA 接收）均正常。若后续要求 focus 事件在生产客户端稳定，仅需前台真实焦点（环境项）。

## 缺什么 / 补测

- 真实焦点迁移（Focus 精确时序）需独占前台；模态前后树变化可加 `--invoke` 扩展到模态触发（环境许可时）。
- 关闭期间退订与进程退出：接收器已实现同线程 Remove + 有界退出（exit 0）。

## 命令与退出码

```
# 构建 OpsTool 候选
GOARCH=amd64 go build -o dist/d3-x64.exe ./cmd/opstool
# 运行（先起 OpsTool experimental，再接收器触发）
uia_receiver-x64.exe OpsToolWorkbench --invoke   # COUNTS prop=2 struct=4 focus=13, NONZERO=1, exit 0
uia_receiver-x86.exe OpsToolWorkbench --invoke   # COUNTS prop=2 struct=4 focus=5,  NONZERO=1, exit 0
```

## 源码改动

- 无 `cmd/opstool` 产品源码改动（断点在客户端 harness，已由 D1 原生接收器解决）。证据日志 2 份。
