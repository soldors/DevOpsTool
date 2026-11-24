# D6 · 三 Scintilla 子窗 · RESULT

Status: PASS

Evidence: INJECT|checks/D6-editors3.log

## 结论

- 三个真实自有 Scintilla 子窗（`internal/editor`，本线所有权）：
  - 三窗 HWND **唯一有效**；各窗**顶部可见行独立**（0/1/2）。
  - 编辑器0 **反向选区**（anchor=14>caret=8，选「数据」UTF-8 字节）保持方向。
  - **关闭中间标签**仅中窗失效，邻居文本不变；**重建**新 HWND 有效。
  - **跨模块往返后**编辑器0 反向选区边界不变（[14,8]）；CJK 草稿保持。
- 结论：三子窗 HWND/选择/视口/CJK 隔离、关闭中间与重建/回返不串——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；默认 GDI。

## 已验（INJECT，`checks/D6-editors3.log`，1 PASS）

- reverse sel [14,8]、firstVisible 隔离、middle-close 隔离、重建有效、邻居文本不变。

## 口径

- 每 `editor.Pane` 独立 HWND/文档；`SelectionEndpoints` 保方向；`Set/GetFirstVisibleLine` 各自；`Destroy` 仅释放该 HWND。

## 参考（R05 多编辑器）

- 参考 R05 多编辑器隔离；采纳：独立视图/选择/视口，关闭/重建隔离。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30ThreeEditorsIsolation' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_editors3_windows_test.go`（1 用例）。
