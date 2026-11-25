# D53 · UIA 实验开关失效反馈 · RESULT

Status: PASS

Evidence: INJECT|checks/D53-switchtest.log

## 结论

- UIA 实验开关失效反馈（`ui_v10_a11y_windows.go providerShouldActivate` + `native_windows.go uiaExperimental`，本线所有权）：
  - **默认关闭**（`uiaExperimental=false`）：命中/布局/focus 走默认 GDI 路径正常，不崩溃（`TestN30UIAOffDefaultsGDI`）。
  - 实验开但 **provider 不可用**：`providerShouldActivate()` 返回 false（不激活 UIA）、无 panic；工作区可操作。
- 结论：UIA 关闭/provider 不可用降级为默认 GDI、工作区可操作——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D53-switchtest.log`）

- UIA 关闭命中/焦点正常、provider 不可用不激活不崩溃。

## 参考（R07 UIA 降级）

- 参考 R07 实验 UIA 降级；采纳：关闭/provider 不可用走 GDI。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30UIAOffDefaultsGDI' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_a11y_switchtest_windows_test.go`（1 用例）。
