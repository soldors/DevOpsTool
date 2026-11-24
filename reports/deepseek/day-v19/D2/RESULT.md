# D2 · 实验 UIA 通知接线 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D2-diff-tests.log
Evidence: INJECT|checks/D2-paintprobe.log
Evidence: LOCAL|checks/D2-probe-rewired.log
Evidence: LOCAL|checks/D2-run-event-probe.log

## 结论

- **已在本线 provider 内实现 UIA 通知接线**（`cmd/opstool/ui_v19_a11y_events_windows.go` + `ui_v11_a11y_fragment_windows.go` 的 `publish` 钩子）：
  - 视图刷新 `publish(old→new)` 时对比差异发事件：名称变化→`UiaRaiseAutomationPropertyChangedEvent(Name)`；启用变化→`PropertyChanged(IsEnabled)`；聚焦迁移→`UiaRaiseAutomationEvent(AutomationFocusChanged)`；节点增/删→`StructureChanged`。
  - 安全约束齐全：仅 `UiaClientsAreListening()` 为真时 Raise；整体 `recover`（Raise 失败绝不影响 GDI）；实验 UIA 默认关闭门禁不变；无监听零开销、GDI 回退不变。provider 按 item id 稳定缓存。
- **diff 计划逻辑 + 降级已 INJECT 验证 PASS**：同状态重复重绘 0 事件；名/启用/焦点/结构差异各自计划正确；provider 缓存稳定；`-paintprobe` GDI `104→103` 无泄漏 `RESULT=PASS`（接线未影响绘制）。
- **真实外部客户端事件投递仍无法在本会话证明**：修正后的探针（订阅成功）对模块切换与 Run（Stop 启用变化）**仍 0 事件**——与 D1 一致：本 headless/shared 会话无有效 UIA 监听/焦点迁移阳性对照，事件投递需交互终端。故事件**投递实链 PARTIAL**（接线实现与计划逻辑已完成并自测）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；外部客户端 PowerShell UIAutomationClient；实验 UIA 默认关、`-uia-experimental` 开启；无真实交互焦点迁移。

## 已验（INJECT）

- `checks/D2-diff-tests.log`（3 PASS）：`TestD2NoChangeNoEvents`（同视 0 事件）、`TestD2NameEnabledFocusStructure`（name/enabled/focus/structure 4 类计划计数正确）、`TestD2ProviderCacheStable`（id 5 provider 稳定缓存；根 id0 不建子 provider）。
- `checks/D2-paintprobe.log`：`gdi-handles 104→103`、`RESULT=PASS`（接线后 GDI 绘制无回归）。

## 已验（LOCAL，投递未达）

- `checks/D2-probe-rewired.log`：订阅 `focusSub=ok propSub=ok structSub=ok`；模块切换后 `SUBJECT_EVENT_COUNTS focus=0 property=0 structure=0`。
- `checks/D2-run-event-probe.log`：订阅 IsEnabled 变化；Invoke「执行查询」后 `ENABLED_PROP_EVENTS=0`。
- 解读：`UiaClientsAreListening()` 在本跨进程 headless 会话未生效或无真实焦点迁移，Raise 被门禁关闭/未产生可见迁移——**零计数不构成“未实现”证据**，但投递实链也无法证明，故 PARTIAL。

## 保留 / 引用前序 + 本轮新增

- 承接 day-v18 联审「provider 更新快照未显式通知客户端，事件通知待独立验证与接线」。**本轮新增**：**实现事件接线**（property/structure/focus Raise + 安全门禁 + recover + 默认关）、diff 计划单测、GDI 无回归；确认真实投递仍受环境限制。
- 落点：`ui_v19_a11y_events_windows.go`（新，本线所有权）、`ui_v11_a11y_fragment_windows.go publish`（+1 钩子调用、uiaWindow.providers 字段；本线所有权）。

## 预期 vs 实际

- 预期：用 D1 通过探针验证真实缺口→在 provider 内实现有证据的接线→外部客户端按类型复验（前后事件顺序/数量，x64/x86 分列，默认关）。
- 实际：**接线已实现 + diff 逻辑/降级/GDI INJECT 通过**；**外部客户端投递前后对比未取得（无有效监听/焦点阳性对照，PARTIAL）**。

## 失败条件 / 缺什么 / 补测步骤

- 缺：**交互终端**使 `UiaClientsAreListening()=true` 且控件真实获焦（阳性对照有效）。补测：
  1. 独占测试桌面启动 `-uia-experimental`，外部客户端订阅（D1 探针阳性对照先为 True）。
  2. 触发 Run→Stop 启用变化、模块切换、焦点迁移，按 x64/x86 记录事件类型/顺序/数量与对象身份，与“接线前”对比。
  3. 关闭窗口核对关闭后无回调、GDI 正常。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD2NoChangeNoEvents|TestD2NameEnabledFocusStructure|TestD2ProviderCacheStable' -v   # 0，3 PASS
go run ./cmd/opstool -render gdi -paintprobe                                                                       # 0，RESULT=PASS，GDI 104→103
pwsh checks/D2-run-event-probe.ps1 -Exe dist/opstool-day19-x64.exe                                                  # 0，投递 0（环境限制）
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v19_a11y_events_windows.go`、`cmd/opstool/ui_v19_a11y_events_windows_test.go`；改 `cmd/opstool/ui_v11_a11y_fragment_windows.go`（publish 钩子 + providers 字段）。无跨线共享 diff。

