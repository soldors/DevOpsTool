# D10 · 宽表和多会话的绘制资源 · RESULT

Status: PASS

Evidence: INJECT|checks/D10-wide-resource.log
Evidence: LOCAL|checks/D10-paintprobe.log

## 结论

- **同进程多会话宽表 + 3 真实编辑器**：5 轮宽表（12 列×40 行）反复排序/筛选/翻页/换主题 + 选中行按可视顺序归属，叠加 3 真实 Scintilla 编辑器切换/关闭中间/重建：
  - 3 编辑器 HWND 有效；关中间仅中窗失效、邻居活；重建新 HWND 有效；
  - 宽表排序/筛选/翻页/主题多轮后 selected 归属当前 `visibleRowOrder` 内；
  - **GDI 句柄无增长**：`base=0 → after=0`（本进程口径；无增量/无泄漏）。
- **真实绘制循环（有效内部 DC，`-paintprobe`）**：`blank-cursor-moves=200 paintCount_delta=0`、`gdi-handles 104→103 delta=-1`、`RESULT=PASS`。
- 模型布局（宽表多次重排）与真实子窗（编辑器生命周期）分层记录；无白帧/重复重绘需修复项。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；默认 GDI。

## 已验

- INJECT `checks/D10-wide-resource.log`：5 轮宽表 + 3 编辑器，gdi 0→0。
- LOCAL `checks/D10-paintprobe.log`：blank-cursor delta=0、GDI 104→103、RESULT=PASS。

## 分层

- 真实窗口/子窗层：3 编辑器 HWND/关闭隔离（PASS）。
- 内存有效 DC 绘制层：paintprobe 重绘/句柄回落（PASS）。
- 前台白帧/重绘延迟：需独占前台，未测（可补）。

## 候选交接

- Win7 x86/x64 + Win10 x64 候选 SHA 见 D7 `checks/D7-candidates.txt`；本轮未完条件：独立目标机、前台、真实 IME/读屏/异 DPI/RDP（见各 PARTIAL）。

## 参考（R03/R05/R07）

- 宽表资源 + 多会话编辑器；采纳：宽表多次重排无泄漏 + 编辑器生命周期 + paintprobe。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD26WideMultiSessionResource' -v   # 0，gdi 0→0
go run ./cmd/opstool -render gdi -paintprobe                       # 0，RESULT=PASS，GDI 104→103
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v26_shell_widetable_resource_windows_test.go`（1 用例）。无产品源码改动。
