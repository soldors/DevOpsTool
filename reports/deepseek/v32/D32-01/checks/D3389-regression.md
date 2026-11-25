# D3389 · 空白悬停重绘回归（合并修复 2d550349 引入）与处置
现象：v32 基线构建 `-paintprobe` → blank-cursor-moves=200 paintCount_delta=1（期望 0），RESULT=FAIL。
对照：v31 候选同机 delta=0 RESULT=PASS；将 `chrome_windows.go` 中 2d550349 的查找焦点保留块临时回退后 delta=0 ⇒ 该合并修复引入 1 次额外重绘。
根因：该块在 `d.hits.reset()` **之前**读取上一帧命中表并按上一帧动作重建 `target`，使绘制期间的焦点/悬停状态在首帧被改写一次，触发一次额外无效重绘。
处置（本包，属 DeepSeek 所有权 chrome_windows.go）：改为本帧绘制完成后再按动作种类 `sql-find-input` 重新定位焦点，不再读取上一帧命中表。
验证：`-paintprobe` 恢复 delta=0 RESULT=PASS；`TestV31FindCaretAfterMinimizeRestore` 与本轮 `TestV32ExplicitRefocusAfterLayout` 仍通过。
建议：Codex 联审时把该改动视作对 2d550349 的修正（语义等价、去掉跨帧读取）。
