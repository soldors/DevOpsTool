# D8 · 多 Scintilla 编辑器视图隔离 · RESULT

Status: PASS

Evidence: INJECT|checks/D8-editors3.log

## 结论

- **三个真实 Scintilla 子窗**（隐藏父窗口 + `editor.Load`）分别设反向选区/CJK 文本/不同首可见行：
  - 三个 HWND **唯一有效**；各窗首可见行**独立**（0/1/2）。
  - 编辑器0 **反向选区**（anchor=14 > caret=8，选「数据」UTF-8 字节）设置成功、方向保持。
  - **关闭中间**：仅中窗 HWND 失效，邻居两窗仍活、**文本不变**（含「数据」/「line4」）。
  - **重建**一个编辑器：新 HWND 有效；编辑器0 反向选区字节边界 [14,8] **不变**。
- 结论：三编辑器 HWND/焦点/视口/字节边界隔离正确，关闭中间与重建不串邻居——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；默认 GDI。

## 已验（INJECT，`checks/D8-editors3.log`，1 PASS）

- `TestD28ThreeEditorsViewIsolation`：reverse sel [14,8]、firstVisible 隔离、中关隔离、邻居文本不变、重建有效。

## 口径

- 每 `editor.Pane` 独立 HWND + 独立 Scintilla 文档；选区 `SelectionEndpoints`（anchor/caret）保方向；首可见行 `Set/GetFirstVisibleLine` 各自独立；关闭 `Destroy` 仅释放该 HWND。

## 参考（R05 编辑器）

- 参考 R05 多编辑器会话/选择；采纳：真实子窗独立视图/选择/视口，关闭/重建隔离。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28ThreeEditorsViewIsolation' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_v28_shell_editors3_windows_test.go`（1 用例）。
