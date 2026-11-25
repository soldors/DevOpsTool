# D33 · Win7 SP1 独立验收 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D33-env.txt

## 结论

- 候选已构建（源 `0b2610c`，见 D40/checks/D40-candidates.txt）：**Win7 x86** `8FDAA95699F18529E63045728375B4D662F00ECC81AAC9BED1B1EDEA08850C5E`(i386)、**Win7 x64** `D9633D5689F338F184273C490C91D1CE89DE5193AB2CA0586D5EAF9E751852D3`(x86-64)，当前机 `-smoke` exit0。
- **独立 Win7 SP1 目标机冷启首帧/Scintilla 输入/最小化还原/另存为**需目标环境；本会话无 → **PARTIAL**（候选+哈希+冒烟已给）。

## 实际环境

- 构建/当前机 Win11 build 26300；无独立 Win7 目标机。

## 双 SHA

- 产品/候选（followup）：`467b36f`（源 `0b2610c`）。
- 报告/证据（原线）：本项提交。

## 缺什么 / 最短复现

- 拷 Win7 x86 候选 → `certutil SHA256` 核对 `8FDAA956…850C5E` → 冷启/输入/最小化还原/另存为。x64 具备补验 `D9633D56…852D3`。

## 源码改动

- 无（候选由 D40 构建）。
