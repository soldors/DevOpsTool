# D34 · Win10 与 Win11 对照 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D34-env.txt

## 结论

- 当前机为 Win11 build 26300，标准候选 x64 `BE3DB0E29997598AD9AE2B4678B8DA9387E9070EB4ACE986EFCCFB180EF5E320` / x86 `D38437B8204706808581ABB7CE2B15E1352518A57AC216DB219CFCD13DF97A21`（D40）冒烟 exit0；Win11 侧同客户区/主题截图见 day-v28 D14/D28。
- **Win10 与 Win11 同候选/客户区/主题对照（初始位置/标题栏/编辑器/关闭重开）**需 Win10 目标机；本会话缺 → **PARTIAL**（Win11 侧证据已备）。

## 实际环境

- Win11 build 26300（Win11 侧证据充分）；缺 Win10 对照机。

## 双 SHA

- 产品/候选（followup）：`467b36f`（源 `0b2610c`）。
- 报告/证据（原线）：本项提交。

## 缺什么 / 最短复现

- 在 Win10 同尺寸(1200×760)/同主题打开，对照 Win11 几何/标题栏/编辑器/关闭重开；记录 `winver` 与字体。复跑截图：`night_capture.ps1 -Size 1200x760`。

## 源码改动

- 无。
