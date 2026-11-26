# DeepSeek v33 · 交付状态（整线完成）
- 分支 `v33-deepseek`，基线 `41bbc911`，**250/250 轮完成**：207 PASS / 43 PARTIAL / 0 BLOCKED。
- 五包均 `READY_WITH_GAPS`；整线 `-Agent DeepSeek -RequireComplete` = RC 0。
- HEAD = `v33-D33-05-end`（见 git tag）；工作树干净。
## 产品改动（3 处，均在所有权内）
1. 新增 `ui_v33_shell_focus_windows.go`：按 (hwnd,module,session) 记忆并回访键盘焦点；`chrome_windows.go paintFrame` 接入。
2. `live_catalog_windows.go`：`catalog-up` 读取中拒绝（父层误出栈）。
3. 焦点解析优先级修复：`sql-obj-search` 兜底置于 exact/sameKind/recalled 之后（修复 D24 回归）。
## 候选（本地 dist/cand，源码 12508663）
x64 D51AA417…ECE0；x86 0C92EE39…4DA8；Win7x64 5C8CAC9C…A3D；Win7x86 7BD9DD1D…F400。
## 门禁
1430 pass / 0 fail / 10 skip；x64/386 build=0；vet=0；候选 GDI/paint/keyboard/UIA 探针全 PASS。
## 43 项缺项
独占前台（实体交互、真实 IME、剪贴板、原生另存为、Narrator、live 入口）与目标机（Win7/Win10/异 DPI/RDP），逐项附复跑步骤；跨线 1 项（Scintilla 子窗名）交 Codex。
## 续跑
- 若需压缩缺项：按各 RESULT/checks 内复跑步骤在目标环境执行后回填。
