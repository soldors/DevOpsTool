# D18 · UIA 关闭期外部引用与后续重开 · RESULT

Status: PASS

Evidence: INJECT|checks/D18-close-reopen.log

## 结论

- UIA provider 关闭/重开生命周期（`ui_v20_a11y_provider*.go` / `ui_v11_a11y_fragment*.go`，本线所有权）：
  - **持有外部引用时关闭**：`u20DropRemovedEventProviders` 释放缓存 provider（count→0），但**外部 AddRef 仍有效**（refs=1，有界保留至释放）（`TestD28UiaCloseWithExternalRefThenReopen`、`TestD20EventProviderExternalHold`）。
  - **重开新实例**：新 hwnd/根、新 provider（非旧对象），归属新代；旧外部引用释放后 refs=0。
  - **无泄漏**：20 次 create/cache/close 循环 pinned 基线不增长（`TestD20EventProviderCacheReleasesOnClose`）；close+reopen pinned base=0→after=0。
- 结论：关闭期外部引用有界退出、迟到来事件随 provider 移除被丢弃、重开归属新实例、无悬挂/pinned 增长——基线正确，无产品缺陷。amd64/386 与默认 GDI 适用（纯 provider 生命周期，平台无关）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；实验 UIA provider 单测。

## 已验（INJECT，`checks/D18-close-reopen.log`，3 PASS）

- `TestD28UiaCloseWithExternalRefThenReopen`（关闭+外部持有+重开+释放，pinned 0→0）、`TestD20EventProviderCacheReleasesOnClose`（20 循环无泄漏）、`TestD20EventProviderExternalHold`（外部持有/移除不丢）。

## 口径

- provider 缓存 `u20EventProvider`；关闭 `u20ReleaseEventProviders`/`u20DropRemovedEventProviders` 释放内部 ref，外部 AddRef 保留；重开 new hwnd/root 新 provider；pinned 全局对象计数监控无增长。

## 参考（R07 无障碍/provider 生命周期）

- 参考 R07 provider/事件；采纳：关闭释放内部 ref、外部引用有界、重开新代、无泄漏。实际采用点：`ui_v20_a11y_provider_windows.go`（u20EventProvider/Release/DropRemoved）、`ui_v11_a11y_fragment_windows.go`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28UiaCloseWithExternalRefThenReopen|TestD20EventProviderCacheReleasesOnClose|TestD20EventProviderExternalHold' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（生命周期正确）。新增 `cmd/opstool/ui_v28_a11y_close_reopen_windows_test.go`（1 用例）。
