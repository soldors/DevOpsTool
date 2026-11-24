# D3 · 事件监听时的引用回收和重入 · RESULT

Status: PASS

Evidence: INJECT|checks/D3-refreentry-tests.log
Evidence: LOCAL|checks/D3-paintprobe.log

## 结论

- 复用 day-v20 的 `u20EventProvider/u20ReleaseEventProviders/u20PinnedCount`，注入验证事件监听下的引用回收与重入（有/无监听分列）：
  - **交替创建/移除虚拟子节点**（10 轮 × 9）后，全局 pinned 对象 **base=0 → peak=9 → after=0（无泄漏）**；每轮移除后缓存清零。
  - **外部持有 + 退订 + 重开**：外部 AddRef 期间 provider 稳定；释放后回收；重开可再取（新 window）。
  - **监听回调期间关闭安全**：无监听 raise 为 no-op；关闭时释放 root + 缓存 **不 panic、pinned 回基线（无泄漏）**。
  - **GDI 重绘无回归**：`-paintprobe gdi-handles 104→103 RESULT=PASS`（句柄稳定）。
- 有监听的真实投递证据层：本会话无有效外部接收（D1/D2 已记），**真实投递层缺项**单列；本项在可控夹具层（有/无监听、重入、关闭）实测 PASS。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。合成 uiaWindow/provider；无真实客户端接收（环境限制）。

## 已验（INJECT，`checks/D3-refreentry-tests.log`，4 PASS）

- `TestD21EventProviderChurn`：10 轮 churn，pinned base=0 peak=9 after=0。
- `TestD21ExternalHoldReopen`：外部持有保活、释放回收、重开再取。
- `TestD21CloseDuringRaiseSafe`：回调期间关闭 raise no-op、释放无泄漏。
- `TestD21GdiHandlesAvailable`：句柄可读（GDI 回归见 paintprobe）。

## 已验（LOCAL，`checks/D3-paintprobe.log`）

- `gdi-handles 104→103 delta=-1 RESULT=PASS`。

## 有/无监听分列

- 无监听：raise no-op、缓存回收正常（本项实测）。
- 有监听：真实接收需独占前台阳性对照（D1 未达）——**保留投递证据缺项**，非本项注入结论。

## 保留 / 引用前序 + 本轮新增

- 承接 day-v20 D2/D3 provider 生命周期与结构事件。**本轮新增**：churn 峰值/基线、外部持有+重开、关闭期间 raise 安全、GDI 无回归。

## 缺什么 / 补测

- 缺：独占前台使外部客户端真实持有并观察回收行为（有监听侧）。补测：独占桌面订阅后交替触发子树增删/关窗，观察回调期间关闭与外部持有时序。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD21EventProviderChurn|TestD21ExternalHoldReopen|TestD21CloseDuringRaiseSafe|TestD21GdiHandlesAvailable' -v   # 0，4 PASS
go run ./cmd/opstool -render gdi -paintprobe   # 0，RESULT=PASS
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v21_a11y_refreentry_windows_test.go`（4 用例）。无产品源码改动。
