# D51 · 高缩放窗口封顶 · RESULT

Status: PASS

Evidence: INJECT|checks/D51-hidpi.log

## 结论

- 高缩放封顶（`native_windows.go initialWindowRect` + `layout`，本线所有权）：150%(144)/200%(192) 小工作区(1280×720) 下初始窗口**整体在工作区内**、非退化；窗内布局编辑区非空（`TestN30HighZoomClamp`）。
- 结论：高 DPI 小工作区启动窗口封顶可见、布局非退化——基线正确，无产品缺陷。真实 150/200% 拖动边界见 D26/实机。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；模拟 DPI 144/192。

## 已验（INJECT，`checks/D51-hidpi.log`）

- 144/192 小工作区封顶、布局非退化。

## 参考（R09 高缩放）

- 参考 R09 高缩放封顶；采纳：工作区夹取、可见。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30HighZoomClamp' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_hidpi_windows_test.go`（1 用例）。
