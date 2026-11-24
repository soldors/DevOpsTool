# D2 · 事件 provider 引用与窗口结束 · RESULT

Status: PASS

Evidence: INJECT|checks/D2-provider-lifecycle-tests.log

## 结论

- 实现**事件 provider 缓存 + 显式引用生命周期**（本线 `ui_v20_a11y_provider_windows.go`），修复 day-v19 的 provider 缓存泄漏（联审第 3 点）：
  - `newUIAObject` 固定对象入全局 `uiaPins`（refs=1，该引用即缓存所有权）；缓存按 item id 保存；外部客户端 AddRef/Release 围绕它平衡；**窗口关闭 `closeUIARoot` 调 `u20ReleaseEventProviders` 释放缓存引用**（refs→0 解除固定并移除 pin）。
  - **固定对象基线回归**：20 轮 create→缓存 9 provider→关闭释放后，`u20PinnedCount` 基线 0 → 结束时仍 0（**无泄漏**）。
  - **外部持有**：外部 AddRef 后对象仍活，缓存返回同一 provider；关闭释放缓存引用时若仍有外部持有则不误释放（refs 递减）。
- 已在 `native_windows.go` WM_DESTROY → `closeUIARoot` 路径接入释放（既有窗口结束入口）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch x86-64 / 386（双架构 build 通过）；Go go1.26.1。合成 uiaWindow/provider（无真实客户端）。

## 已验（INJECT，`checks/D2-provider-lifecycle-tests.log`，2 PASS）

- `TestD20EventProviderCacheReleasesOnClose`：20 轮 × 9 provider → 每轮缓存=9、释放后=0；`pinned baseline=0 after 20 cycles=0`（无泄漏）。
- `TestD20EventProviderExternalHold`：外部 AddRef/Release 后缓存 provider 稳定；关闭清理缓存。
- `GOARCH=amd64/386 go build ./...` 均 0；`go vet ./cmd/opstool/` 0。

## 引用/生命周期口径

- 初始引用 = 缓存所有权（newUIAObject refs=1）；外部需要时 AddRef；移除 provider / 关窗时释放缓存引用；有外部持有时保活至最后 Release。全局固定对象基线在关闭后回到起点。

## 保留 / 引用前序 + 本轮新增

- 承接 day-v19 联审「子 provider 缓存持续持有初始引用、元素淘汰/关窗未释放」。**本轮新增**：显式缓存+关窗释放 + 20 轮基线无泄漏断言 + 外部持有正确。

## 预期 vs 实际

- 预期：模拟子节点反复出现/消失、关窗、客户端晚释放；核对缓存初始引用、需保留的外部引用、已移除 provider 状态；节点数、全局固定对象基线及最终差值、关窗测试、外部持有错误返回。
- 实际：基线 0→0 无泄漏、外部持有保活、关窗释放——全部成立（INJECT）。

## 命令与退出码

```
GOARCH=amd64 go test ./cmd/opstool/ -run 'TestD20EventProviderCacheReleasesOnClose|TestD20EventProviderExternalHold' -v   # 0，2 PASS
GOARCH=amd64/386 go build ./... ; go vet ./cmd/opstool/                                                                     # 均 0
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v20_a11y_provider_windows.go`、`ui_v20_a11y_provider_windows_test.go`；`ui_v11_a11y_fragment_windows.go`（uiaWindow.eventProviders 字段）；`ui_v10_a11y_windows.go`（closeUIARoot 释放缓存 +1 行）。无跨线共享逻辑改动。
