# D6 · UIA API 不可用与 GDI 回退 · RESULT

Status: PASS

Evidence: INJECT|checks/D6-fallback-tests.log
Evidence: LOCAL|checks/D6-paintprobe.log

## 结论

- 注入"通知入口不可用 / 零监听 / 错误返回"条件，验证修正后 UIA 通知在不可用与默认 GDI 下的安全性（R07/R09）：
  - **API 不可用/无 provider**：`u20RaisePropertyBool/Name/Structure/Focus` 在 provider=0 或 API 缺失时返回 **E_INVALIDARG(0x80070057)**，**不 panic**（安全失败）。
  - **默认模式不进事件路径**：`providerShouldActivate()`（实验关）为 false，默认 GDI 运行不激活 provider、不触发 raise。
  - **无客户端 publish raise no-op**：`u20RaiseOnPublish` 在无监听时安全 no-op、provider 正常释放。
  - **GDI 回退无回归**：默认 `-paintprobe` `gdi-handles 104→103 delta=-1 RESULT=PASS`；默认 `-smoke -render gdi` exit 0 / workbench visible / SQL highlighted。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。默认实验 UIA 关；注入/默认模式。

## 已验（INJECT，`checks/D6-fallback-tests.log`，3 PASS）

- `TestD20NotifyUnavailableSafe`：nil-provider 四类 raise 均返回 `E_INVALIDARG(0x80070057)`，不崩溃。
- `TestD20DefaultModeNoRaisePath`：`providerShouldActivate()==false`（实验关）。
- `TestD20PublishNoopWithoutClient`：无监听 publish raise 安全 no-op，provider 释放。

## 已验（LOCAL，`checks/D6-paintprobe.log`）

- `gdi-handles start=104 end=103 delta=-1`、`RESULT=PASS`（默认 GDI 绘制无泄漏）；默认 `-smoke` exit 0。

## 保留 / 引用前序 + 本轮新增

- 承接 D1–D4 修正实现。**本轮新增**：不可用/零监听/默认模式三条降级路径 + GDI 回退无回归实测。

## 预期 vs 实际

- 预期：注入模拟通知入口不可用、监听为零、返回错误；运行默认 GDI 及实验模式的窗口/键盘检查；默认模式不触发事件路径。
- 实际：不可用安全返回、默认不触发、无客户端 no-op、GDI 回退无回归——全部成立（INJECT+LOCAL）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20NotifyUnavailableSafe|TestD20DefaultModeNoRaisePath|TestD20PublishNoopWithoutClient' -v   # 0，3 PASS
go run ./cmd/opstool -render gdi -paintprobe   # 0，RESULT=PASS，GDI 104→103
dist/opstool-day20-x64.exe -smoke -render gdi   # exit 0
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v20_a11y_fallback_windows_test.go`（3 用例）。无产品源码改动。
