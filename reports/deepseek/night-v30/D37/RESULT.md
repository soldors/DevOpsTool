# D37 · 标题栏按钮 DPI 边缘 · RESULT

Status: PASS

Evidence: INJECT|checks/D37-titlebar-dpi.log

## 结论

- 标题栏按钮 DPI 边缘（`chrome_windows.go topBarControls` + `layout`，本线所有权）：
  - 96/120/144 下主题/设置/最小/最大/关闭矩形**在顶栏内、非空**；三个窗口按钮**互不重叠**（`TestN30TitlebarButtonsDPI`）。
  - 图标居中于按钮矩形（newIcon 短边正方形，D12 已验边界）。
- 结论：三档 DPI 窗口按钮/设置/主题图标边界与热区正确——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；模拟 DPI。

## 已验（INJECT，`checks/D37-titlebar-dpi.log`）

- 三档按钮在顶栏内/非空/不重叠。

## 参考（R09 标题栏/DPI）

- 参考 R09 按钮几何/DPI；采纳：在栏内不重叠、图标居中。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30TitlebarButtonsDPI' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_titlebar_dpi_windows_test.go`（1 用例）。
