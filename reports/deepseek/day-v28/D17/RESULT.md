# D17 · 实验 UIA 的屏幕坐标与命中 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D17-providerpoint.log

## 结论

- **ElementProviderFromPoint 命中**（`ui_v11_a11y_fragment_windows.go uiaPoint/uiaContains`，本线所有权）逻辑验证（INJECT）：
  - 点在白名单 items.bounds 内 → 返回该 child（TabA、执行查询分别命中）（`TestD28UiaPointMultiItem`）。
  - 点在 view.bounds 内但非节点 → 返回 root（窗口名）。（同上）
  - 点在外 → 无节点命中。
  - 复用 `TestV11FragmentPointABI`（负坐标 view + item 命中，`SQL 工作台`）。
  - Bounds 与命中使用同一 `[4]float64` 坐标系（x,y,w,h），包含关系 `uiaContains` 一致。
- **外部客户端真实屏幕坐标**（窗口移动后 Bounds 更新、最小化后 Bounds、ElementProviderFromPoint 屏幕点）：本会话以 `-WindowStyle Hidden` 外部探测时，按钮中心点返回 root 而非按钮（隐藏窗屏幕/Bounds 坐标与 provider 视角不一致，非结论性）；根因需**可见前台窗口**下复核（provider 视角与外部屏幕坐标一致性）。→ 外部真实坐标链路 **PARTIAL**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；实验 UIA；外部 UIAutomationClient（辅助）；桌面共用。

## 已验（INJECT，`checks/D17-providerpoint.log`，2 PASS）

- `TestD28UiaPointMultiItem`（多 item 命中/root 回退/外点无命中）、`TestV11FragmentPointABI`（负坐标命中）。

## 缺什么 / 补测（PARTIAL 原因）

- 可见前台窗口：外部客户端读节点 Bounds → 移动窗口 → 复核 Bounds 平移量 = 窗口位移；最小化后 Bounds 收敛；`ElementProviderFromPoint` 用真实屏幕点命中所点按钮。需专用前台；模拟/注入与真实单列。

## 参考（R07 无障碍/坐标）

- 参考 R07 UIA 命中/坐标；采纳：items.bounds 扫描命中 + root 回退、同一坐标系。实际采用点：`ui_v11_a11y_fragment_windows.go uiaPoint/uiaContains`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28UiaPointMultiItem|TestV11FragmentPointABI' -v   # 0，2 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（命中逻辑正确）。新增 `cmd/opstool/ui_v28_a11y_point_windows_test.go`（1 用例）。
