# D27 · 多编辑器的资源压力 · RESULT

Status: PASS

Evidence: INJECT|checks/D27-resource.log

## 结论

- 多编辑器资源压力（`internal/editor` + `paint_probe.gdiObjectCount`，本线所有权）：5 轮 × 3 真实编辑器开关 + 结果切换，所有 HWND 有效；**GDI 句柄 base=45→after=45（无泄漏）**（`TestN30MultiEditorResource`）。
- 结论：多编辑器反复开关/结果切换后 HWND 有效、GDI 无增长——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；默认 GDI。

## 已验（INJECT，`checks/D27-resource.log`）

- 5×3 pane 开关 HWND 有效、GDI 45→45。

## 参考（R05 编辑资源/R07 资源）

- 参考 R05 多编辑器资源；采纳：反复开关无 GDI 泄漏。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30MultiEditorResource' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_resource_windows_test.go`（1 用例）。
