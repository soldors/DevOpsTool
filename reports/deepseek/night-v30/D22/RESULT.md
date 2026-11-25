# D22 · UIA provider 关闭期 · RESULT

Status: PASS

Evidence: INJECT|checks/D22-providerclose.log

## 结论

- UIA provider 关闭期（`ui_v20_a11y_provider_windows.go`，本线所有权）：
  - **外部引用/订阅期间关闭**：`u20DropRemovedEventProviders` 释放缓存(count→0)，外部 AddRef 保留(refs=1)（`TestN30UiaProviderCloseReopen`）。
  - **重开**新实例（新 hwnd/root/provider，非旧对象）；外部引用释放后 refs=0。
  - **pinned 无泄漏**：close+reopen pinned base→after 不增；20 循环 create/cache/close 无泄漏（`TestD20EventProviderCacheReleasesOnClose`）；外部持有/移除不丢（`TestD20EventProviderExternalHold`）。
  - 默认 GDI 路径可用（provider 生命周期纯逻辑，无 listener 时不 raise，D20 fallback 已验）。
- 结论：关闭期引用清理、重开稳定、默认 GDI 路径、无 pinned 泄漏——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；实验 UIA provider 单测。

## 已验（INJECT，`checks/D22-providerclose.log`，3 PASS）

- 外部持有/释放、重开新实例、无 pinned 泄漏。

## 参考（R07 provider 生命周期）

- 参考 R07 provider/引用；采纳：内部释放+外部有界、重开新代、无泄漏。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30UiaProviderCloseReopen|TestD20EventProviderCacheReleasesOnClose|TestD20EventProviderExternalHold' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_a11y_providerclose_windows_test.go`（1 用例）。
