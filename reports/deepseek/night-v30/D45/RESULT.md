# D45 · 第一轮探针复验 · RESULT

Status: PASS

Evidence: LOCAL|checks/D45-keyboardprobe.log
Evidence: LOCAL|checks/D45-paintprobe.log

## 结论

- 探针复验（`-paintprobe` + `-keyboardprobe`，本线所有权）：
  - **paintprobe**（D42）：200 空白悬停 delta=0、GDI 104→105、RESULT=PASS。
  - **keyboardprobe**：各模块焦点区域 `focus_regions`（API 28/SQL 追踪 13/SSH 16/审计 15/资产 27）、`blank_labels=0`，RESULT=PASS——键盘焦点链完整、无空标签。
- 结论：GDI 绘制探针与键盘探针均 PASS，焦点链完整——基线正确。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI（本线无 D2D，单列）。

## 已验（LOCAL）

- `checks/D45-keyboardprobe.log`：多模块 focus_regions/blank_labels=0/RESULT=PASS。
- D42 paintprobe：RESULT=PASS。

## 参考（R09 探针）

- 参考 R09 GDI/键盘探针；采纳：paintprobe+keyboardprobe。

## 命令与退出码

```
go run ./cmd/opstool -render gdi -paintprobe    # RESULT=PASS（见 D42）
go run ./cmd/opstool -render gdi -keyboardprobe # RESULT=PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 2 日志。

