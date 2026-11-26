# D3698 · IME 缺项（记录本轮接口与缺什么）
- 已验（INJECT）：`inputTarget()` 按 `(kind)` 返回组合目标；`beginInputComposition/applyIMECommit/cancelInputComposition` 写入正确字段（D3676–D3678）。
- 缺项（LOCAL）：真实微软拼音候选窗位置与提交串（D3679）、真实多标签未提交组合落点（D3680）、异 DPI 候选（D3690）。
- 复跑：独占桌面 + 微软拼音，按 D3679/D3680/D3690 步骤记录候选窗矩形、query、各标签文本。
<!-- group10 -->
