# D26 · RDP/多屏几何恢复 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D26-multidpi.log

## 结论

- 确定性多屏几何（`layout_windows.go computeLayout`，本线所有权）：主屏/左副屏负坐标/右 4K 屏三工作区在 96/144/192 下编辑区/结果区非空、分栏夹在编辑与结果之间、按宽高构建（平移不变）（`TestN30MultiScreenGeometry`）。
- **真实 RDP 断开重连、系统缩放工作区切换的 DWM 实测**需授权 RDP/异 DPI 目标环境；本会话无 → **PARTIAL**（确定性几何 + 复跑命令已保存，实机单列）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；模拟 DPI/工作区。

## 已验（INJECT，`checks/D26-multidpi.log`）

- 三工作区×三 DPI 几何一致、分栏位置。

## 缺什么 / 补测（PARTIAL）

- RDP 重连：记录重连后字体/分栏/光标/命中；异 DPI 双屏拖动。复跑：`go test ./cmd/opstool/ -run 'TestN30MultiScreenGeometry|TestN30DPISameFrame' -v`。

## 参考（R09 RDP/多屏）

- 参考 R09 多屏几何；采纳：确定性几何、分栏一致。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30MultiScreenGeometry' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_multidpi_windows_test.go`（1 用例）。
