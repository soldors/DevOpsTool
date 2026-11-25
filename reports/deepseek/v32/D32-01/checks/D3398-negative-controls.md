# D3398 · 回归负例与模型覆盖范围
## 已证负例（会失败）
1. 空字体栈 panic：`5e55a30b` 临时工作树 `TestPrefixReproEmptyStackPanics` → panic: index out of range [-1]（fail,fail）。
2. 查找焦点跨帧保持回归：v32 基线构建 `-paintprobe` → paintCount_delta=1 RESULT=FAIL；重写实现后 delta=0 PASS。
3. 深色主按钮对比：`TestV32ContrastTokens` 若对深色也要求 ≥3.0 则失败（实测 2.27），故本轮按发现登记为 PARTIAL 并交 Codex。
## 仅模型/注入覆盖（非实机）
- 全部 D3357–D3393 的 INJECT/SIM_DPI 轮次：断言基于真实产品代码路径与 GDI 资源，但未做实体输入/真实目标机。
- 实体双击/拖动（D3369/D3370）、独立目标 DPI/双屏（D3394）保留 PARTIAL。
<!-- group10 evidence -->
