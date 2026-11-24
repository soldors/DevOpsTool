# D3 · 结构事件与重复通知处理 · RESULT

Status: PASS

Evidence: INJECT|checks/D3-structure-x64.log
Evidence: INJECT|checks/D3-structure-x86.log

## 结论

- 实现**结构变更事件计划 + 专用 4 参 raise**（本线 `ui_v20_a11y_structure_windows.go`），修复 day-v19 联审第 2 点（结构事件原走通用入口、源可能为已移除子节点）：
  - 由**有效的父 provider（窗口 root）** 发出 `UiaRaiseStructureChangedEvent(provider, type, int* runtimeId, len)`；每个 plan 携带被增/删子节点的 **RuntimeID `{UiaAppendRuntimeID, id}`**（归属正确）。
  - 增/删/缩减子树：ChildAdded / ChildRemoved（含全删 N 条）；**相同快照 → 0 重复**（去重）。
- 以真实 root provider 调用 raise 返回 `S_OK(0x0)`，双架构一致。发送侧对象标识别（RuntimeID）已核；外部客户端接收侧顺序见 D4（受环境限制）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x86-64 / 386；Go go1.26.1。合成 view 快照 + 真实 host root provider（UiaHostProviderFromHwnd）。

## 已验（INJECT，`checks/D3-structure-x64.log` / `D3-structure-x86.log`，各 4 PASS）

- `TestD20StructureAddRemoveShrink`：{1,2}→{1,2,3} 1×ChildAdded(rt=[3,3])；{1,2,3}→{1,2} 1×ChildRemoved；{1,2,3}→{} 3×remove。
- `TestD20StructureIdenticalZeroDup`：相同快照 → 0 事件（零重复）。
- `TestD20StructureRuntimeIDOwner`：RuntimeID=[UiaAppendRuntimeID, 7] 归属正确。
- `TestD20RaiseStructureFromRootSOK`：从 root provider 发结构事件返回 `S_OK(0x0)`（x64 与 x86）。

## 发送/接收口径

- 发送侧：父(root)provider + 子 RuntimeID 归属（本项已核 S_OK + plan 正确）。
- 接收侧：独立客户端顺序/对象标识 = D4 矩阵（需阳性对照，环境受限部分 PARTIAL）。

## 保留 / 引用前序 + 本轮新增

- 承接 day-v19 联审结构事件缺陷。**本轮新增**：专用 4 参 API + 父 provider 归属 + RuntimeID + 零重复，双架构 S_OK。

## 预期 vs 实际

- 预期：专用结构通知验证增加/移除/缩减子树；有效父 provider 发出、RuntimeID 归属、相同快照零重复；真实/注入分别注明；独立客户端已收到则附发送/接收顺序。
- 实际：plan + 从 root raise S_OK + RuntimeID + 零重复 全部成立（INJECT，双架构）；外部接收侧顺序留 D4。

## 命令与退出码

```
GOARCH=amd64 go test ./cmd/opstool/ -run 'TestD20StructureAddRemoveShrink|TestD20StructureIdenticalZeroDup|TestD20StructureRuntimeIDOwner|TestD20RaiseStructureFromRootSOK' -v   # 0，4 PASS
GOARCH=386   同上   # 0，4 PASS
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v20_a11y_structure_windows.go`、`ui_v20_a11y_structure_windows_test.go`。无共享 diff。
