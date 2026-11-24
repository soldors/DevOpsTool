# D4 · UIA 真实接收双架构矩阵 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D4-plan-tests.log
Evidence: LOCAL|checks/D4-reception-x64.log
Evidence: LOCAL|checks/D4-reception-x86.log
Evidence: INJECT|checks/D4-reception.ps1

## 结论

- 已实现并接线**修正后的 UIA 通知**（D1 by-value 属性 + D2 ref 管理 provider + D3 专用结构），在 `publish(old→view)` 处按差异 Raise（`u20RaiseOnPublish`，`UiaClientsAreListening` 门禁 + recover，实验默认关）。
- **计划逻辑 + 无客户端 no-op 已 INJECT 验证 PASS**（`u20PlanProperty` name/enabled/focus 各 1、相同 0；无客户端 raise 安全 no-op）。
- **真实外部接收矩阵 PARTIAL**：外部客户端对 x64/x86 实例三类订阅（Focus/IsEnabled/Structure）**均成功注册**（`subFocus=ok subProp=ok subStruct=ok`），但触发后 `counts focus=0 prop=0 struct=0`；**阳性对照（标准 provider 子树）同样 0 结构事件** —— 本 headless/共用会话无真实焦点迁移/树变更，**无有效阳性对照**，故零计数不能判定投递（与 day-v19 同环境限制）。按任务「无阳性对照的类型保留 PARTIAL」。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x64/x86 候选 + Go 双架构；外部客户端 PowerShell UIAutomationClient；桌面共用（无独占/无真实焦点迁移）；实验 UIA `-uia-experimental`，默认关。

## 已验（INJECT，`checks/D4-plan-tests.log`，2 PASS）

- `TestD20PlanPropertyFocus`：name/enabled/focus 变化各 1 条计划；相同视图 0。
- `TestD20RaiseOnPublishNoClientNoop`：无客户端时 raise 安全 no-op（不 panic、不影响）。
- （D1/D2/D3 已分别证明 Raise 双架构返回 S_OK、provider 无泄漏、结构零重复。）

## 已验（LOCAL 接收矩阵，`checks/D4-reception-x64.log` / `D4-reception-x86.log`）

- x64：`subFocus=ok subProp=ok subStruct=ok counts focus=0 prop=0 struct=0`。
- x86：同上。
- 阳性对照：`POSCTRL subStruct=ok structEvents=0`（本会话标准 provider 也未收到结构事件 → 无有效对照）。

## 保留 / 引用前序 + 本轮新增

- 承接 day-v19 D1/D2/D4 与联审。**本轮新增**：修正后的 raise 全部接线 + plan/no-op PASS；双架构订阅成功；确认接收实链仍受"无阳性对照/无真实焦点迁移"限制。

## 预期 vs 实际 / 缺什么 / 补测

- 预期：先跑有效外部阳性对照，再让独立客户端观察焦点/IsEnabled/结构变化；x64/x86 各订阅/触发/参数/重复；无阳性对照类型 PARTIAL。
- 实际：订阅成功、plan/raise 实现正确、Raise 双架构 S_OK；**接收侧 0（无有效阳性对照）→ PARTIAL**。
- 缺：**交互终端**（`UiaClientsAreListening=true` 且控件真实获焦）。补测：独占桌面启动阳性对照控件（真实获焦）先确认订阅链路收到事件，再对 OpsTool 触发 Run→Stop/焦点/结构变化，按 x64/x86 记录类型/参数/重复。

## 命令与退出码

```
GOARCH=amd64 go test ./cmd/opstool/ -run 'TestD20PlanPropertyFocus|TestD20RaiseOnPublishNoClientNoop' -v   # 0，2 PASS
pwsh checks/D4-reception.ps1 -Exe dist/opstool-day20-x64.exe -Arch x64   # 订阅 ok，接收 0（无阳性对照）
pwsh checks/D4-reception.ps1 -Exe dist/opstool-day20-x86.exe -Arch x86   # 同上
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v20_a11y_publish_windows.go`、`ui_v20_a11y_publish_windows_test.go`；`ui_v11_a11y_fragment_windows.go publish`（+1 钩子调用）。证据脚本 `checks/D4-reception.ps1` + 两日志 + plan 日志。
