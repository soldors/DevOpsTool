# D10 · SQL 工作区资源与候选交接 · RESULT

Status: PASS

Evidence: INJECT|checks/D10-threeeditors.log
Evidence: LOCAL|checks/D10-paintprobe.log

## 结论

- **三个真实 Scintilla 子窗**（隐藏父窗口 + `editor.Load`）反复：切标签、缩紧凑（Resize 递减）、换主题（ApplyTheme 浅/深交替）、关中间标签、重建、恢复选区：
  - 每轮 3 窗 **HWND 有效且唯一**；各窗文本/选区 [i,i+3] 独立互不串；
  - **关中间**仅中窗 HWND 失效，相邻两窗仍活且文本保留；**重建**新 HWND 有效；
  - **GDI 无增长**：`base=0 → after=0`（本进程计数口径；无增量/无泄漏）。
- **真实绘制循环（有效内部 DC，`-paintprobe`）**：`blank-cursor-moves=200 paintCount_delta=0`（空白悬停零重绘）、`gdi-handles 104→103 delta=-1`、`RESULT=PASS`。
- 窗口层 × 内存绘制层分别记录；无白帧/重复重绘需修复项。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；默认 GDI。

## 已验

- INJECT `checks/D10-threeeditors.log`：3 编辑器重排/主题/关闭/重建 HWND ok、中关隔离、文本+选区独立、gdi 0→0。
- LOCAL `checks/D10-paintprobe.log`：blank-cursor delta=0、GDI 104→103、RESULT=PASS。

## 分层

- 真实窗口/子窗层：3 编辑器 HWND/文本/选区/关闭隔离（PASS）。
- 内存有效 DC 绘制层：paintprobe 重绘/调整大小/句柄回落（PASS）。
- 前台白帧/重绘延迟：需独占前台，未测（可补）。

## 候选交接

- Win7 x86/x64 + Win10 x64 候选 SHA 见 D8 `checks/D8-candidates.txt`；本轮未完条件：独立目标机、前台、真实 IME/读屏/异 DPI/RDP（见各 PARTIAL 项）。

## 参考（R05 会话/R07 资源）

- 3 编辑器独立会话资源；采纳：真实子窗生命周期 + 选区独立 + GDI 无增长。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD25ThreeEditorsResourceRegression' -v   # 0，PASS，gdi 0→0
go run ./cmd/opstool -render gdi -paintprobe                            # 0，RESULT=PASS，GDI 104→103
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v25_shell_threeeditors_windows_test.go`（1 用例）。无产品源码改动。
