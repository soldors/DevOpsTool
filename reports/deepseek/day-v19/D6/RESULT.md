# D6 · UIA 提交前后视图去重回归 · RESULT

Status: PASS

Evidence: INJECT|checks/D6-viewdiff-tests.log

## 结论

- 在内存中用合成快照验证 D2 引入的 `uiaPlanViewDiff`（提交前后视图差异计划）的**去重与确定性**（R07）：
  - **同状态重复重绘 → 0 事件**（publish 相同/等值 view 不刷屏通知）；
  - **有效状态切换 → 只发对应事件**（stop enabled true 仅 1 条 property-enabled，无多余 structure/focus）；
  - **关闭边界（view 清空）→ 全部结构移除（N structure），不发 focus**；
  - **节点 ID 变化 → 视为移除+新增（2 structure）**。
- 该逻辑即“哪些变化应进入通知计划”的差异断言，独立于枚举/Invoke（后者仅作对照、不计入通知测试）。PASS。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。纯内存快照（无窗口/UIA 客户端）。

## 已验（INJECT，`checks/D6-viewdiff-tests.log`，4 PASS）

- `TestD6RepeatedSameStateNoEvents`：相同/等值 view → 0 事件（去重）。
- `TestD6ValidStateSwitchExact`：仅 stop enabled 变 true → 恰 1 条 property-enabled。
- `TestD6CloseBoundaryNoFocus`：清空 view → 2 structure、0 focus。
- `TestD6NodeIDChangeAsStructure`：id 1→9（同 key 不同 id）→ 2 structure。

## 保留 / 引用前序 + 本轮新增

- 复用 D2 的 `uiaPlanViewDiff` 实现与既有枚举/Invoke 回归（仅对照）。**本轮新增**：去重/关闭边界/ID 变化/状态切换四类边界的内存断言，固化“提交前后视图差异计划”契约。

## 预期 vs 实际

- 预期：以合成快照覆盖同状态重复重绘、有效状态切换、节点 ID 变化和关闭边界，内存验证哪些变化进入通知计划；差异断言 + 单独注入证据；复用枚举/Invoke 回归但不计为通知测试。
- 实际：四类边界断言全部成立（INJECT），与枚举/Invoke 回归分开。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD6RepeatedSameStateNoEvents|TestD6ValidStateSwitchExact|TestD6CloseBoundaryNoFocus|TestD6NodeIDChangeAsStructure' -v   # 0，4 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v19_a11y_viewdiff_windows_test.go`（4 用例）。无产品源码改动。
