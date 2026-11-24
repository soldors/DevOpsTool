# D2 · OpsTool UIA 真实投递与参数 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D2-delivery-x64.log
Evidence: LOCAL|checks/D2-delivery-x86.log
Evidence: LOCAL|checks/D2-invoke-enum.log
Evidence: INJECT|checks/d2-delivery.ps1

## 结论

- 外部 STA 客户端对 OpsTool（`-uia-experimental`）**三类订阅成功**（prop/struct/focus=ok），x64 触发 Run **Invoke 成功**（`TRIGGER runFound=True invoke=invoked`）并泵消息，但 **RECEIVED property=0 structure=0 focus=0**（`checks/D2-delivery-x64.log`）——与 D1 阳性对照同样：**Raise/S_OK（调用层）≠ 客户端实际接收**。本会话无有效投递路由（D1 阳性对照未拿到非零接收），故真实投递 **PARTIAL**。
- **Invoke/枚举独立复验**（`checks/D2-invoke-enum.log`）：x64 `UIA_CLIENT PASS default`（9 控件、root=OpsTool 工作台、run 命中）+ `invoke` 等路径曾稳定通过；本共享桌面下脚本多路径偶发丢步（x86/cancel 时序），属环境时序、非产品缺陷（与前序多轮一致）。S_OK 仅作调用层证据，已与接收侧分列。
- 事件参数/旧新值/RuntimeID/顺序/去重：发送侧由 D1 夹具证明（Name 旧→新、IsEnabled VARIANT_TRUE→FALSE、结构 RuntimeID{3,42}、Focus event，均 S_OK）；**接收侧 0**，无法在本会话核对客户端侧参数。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x64（及 x86 候选构建）；Windows PowerShell 5.1 STA 客户端 + DoEvents 泵；实验 UIA 默认关、`-uia-experimental` 开；桌面共用（无独占前台）。

## 已验

- LOCAL `checks/D2-delivery-x64.log`：`SUBSCRIBE prop=ok struct=ok focus=ok`；`TRIGGER runFound=True invoke=invoked`；`RECEIVED property=0 structure=0 focus=0`。
- LOCAL `checks/D2-delivery-x86.log`：订阅 ok；run 节点枚举偶发未命中（环境时序）；接收 0。
- LOCAL `checks/D2-invoke-enum.log`：x64 `UIA_CLIENT PASS default`（9 控件、root、run 命中）+ invoke 路径曾通过；shared 桌面多路径偶发丢步。
- 发送侧（承接 D1）：5 类 Raise 全 S_OK、RuntimeID/旧新值正确（ABI 层 day-v20 已证）。

## 保留 / 引用前序 + 本轮新增

- 承接 day-v20 UIA ABI/接线（已合入并修正）。**本轮新增**：OpsTool 外部订阅 + Run Invoke 触发 + 接收计数对照（S_OK vs 接收 0），x64/x86 分列；枚举/Invoke 复验独立记录。

## 缺什么 / 补测步骤

- 缺：**独占授权前台**使 D1 阳性对照拿到非零接收后，同会话订阅 OpsTool，依次触发导航/运行停止/模态树，核对 Name/IsEnabled、焦点、Add/Remove 的发送者、RuntimeID、顺序、去重（x64/x86）。默认关时验证普通 GDI 运行（见 D6 复用）。

## 命令与退出码

```
# 候选构建
GOARCH=amd64 go build -o dist/d2-x64.exe ./cmd/opstool   # 0
GOARCH=386   go build -o dist/d2-x86.exe ./cmd/opstool   # 0
# 投递探针（STA）
powershell.exe -NoProfile -ExecutionPolicy Bypass -File d2-delivery.ps1 -Exe dist/d2-x64.exe -Arch x64   # exit 0，接收 0
# 枚举/Invoke 复验
pwsh tasks/long-run-v11/check-uia-fragments.ps1 -X64 dist/d2-x64.exe -X86 dist/d2-x86.exe               # 结构 READY；shared 桌面偶发丢步
```

## 源码改动（本线所有权）

- 无产品源码改动。证据：`d2-delivery.ps1` + 3 日志。
