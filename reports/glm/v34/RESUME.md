# GLM v34 · RESUME
## 状态
- `v34-glm`，基线 `dd161c05`；五包完成，250 行台账。
- 计数 199 PASS / 51 PARTIAL / 0 BLOCKED；五包均 READY_WITH_GAPS。
## 环境缺项
- 真实 SSH/SFTP 服务（G34-03 的 31 项 PARTIAL）。
- 独占桌面：实体输入、剪贴板、中文 IME、原生另存为/对话框。
- 目标系统：Win7 x86/x64、Win10、异 DPI 屏、RDP。
## 真实失败与修复
- `apiRequestByID` 被 PowerShell 多行 replace 改坏（残留 continue/多余 }）→ 整文件重写修复。
- 检索初始实现忽略折叠状态导致选择停在隐藏项 → 非检索态跳过折叠集合后修复。
- G4043 选用的 `TestG84RequestRowLongURLStillLeftAligned` 实际会 t.Skip → 换用 `TestG84RequestRowNarrowNeverOverlapsSend`。
- 跨组复用同一日志文件触发 "duplicate evidence path and test reference" → 改为每组独立日志并逐组 re-advance。
- `^G39` 正则漏掉 G4000 → 台账重排；轮号正则必须 `^G\d{4},`。
## 未完成事项
- 无（250 轮、五包 end、整线 FINAL/RECONCILIATION 已交付）。
## 下一步命令
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent GLM -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v34" -RequireComplete
