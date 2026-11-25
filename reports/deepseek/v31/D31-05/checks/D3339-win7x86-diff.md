# D3339 · 基线 Win7 x86 与新候选差异说明
- 基线（用户首轮通过）Win7 SP1 x86 候选：见用户验收记录（day-v28/v29 交接）。
- 本线新候选 Win7 x86：SHA256 F56FBF7C23CA98F2BB4F9E2E9FEA4D4A1ACE396842117D4B88FB2CFF637DB31F
  （工具链 win7-local-1.26.1，PE=i386，当前机冒烟 exit0）。
- 差异：源码较基线包含 v31 五包修复（focus clamp、负坐标布局、find 恢复、结果身份等）。
- 目标机结论：新候选尚未在 Win7 SP1 x86 实机复跑；基线通过记录不可直接外推到新 SHA。
  复跑步骤见 D3311。
