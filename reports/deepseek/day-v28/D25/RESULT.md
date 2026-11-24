# D25 · 候选离线复验脚本 · RESULT

Status: PASS

Evidence: LOCAL|checks/D25-selftest.log
Evidence: LOCAL|checks/D25-real-candidate.log

## 结论

- 交付只读候选复验脚本 `tasks/day-v28/drivers/deepseek/verify_candidate.ps1`（+ `d25_selftest.ps1`，本线所有权 drivers）：
  - 只读核对 **存在性 / SHA256 / PE 架构 / 可选 -smoke 启动退出码**；不修改候选、不写系统目录。
  - 诊断**可区分**：`MISSING`(exit3) / `HASH_MISMATCH`(exit4) / `ARCH_MISMATCH`(exit5) / `SMOKE_FAIL`(exit6) / `OK`(exit0)。
- **自测（干净临时目录）`SELFTEST_RESULT=True`**：MISSING→exit3、HASH_MISMATCH→exit4、ARCH_MISMATCH→exit5、OK→exit0，四诊断独立。
- **真实候选复验**：本线构建 `cand-x64.exe` 以正确 SHA/arch + `-Smoke` → `OK`（exit 0），冒烟通过。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；PowerShell 7；临时目录（合成）；本线构建候选。

## 已验

- LOCAL `checks/D25-selftest.log`：四诊断区分 + `SELFTEST_RESULT=True`。
- LOCAL `checks/D25-real-candidate.log`：真实候选 SHA/arch/-Smoke → OK exit0。

## 口径

- 只读：`Get-FileHash` + 只读 PE 头解析(0x3C→PE+4 Machine)→架构；`-Smoke` 以 `-smoke -render gdi` 启动检查退出码；每分支独立退出码便于 CI 区分。

## 参考（R09 候选/交付）

- 参考候选交付校验；采纳：SHA/架构/冒烟三关 + 诊断分码。

## 命令与退出码

```
pwsh -File tasks/day-v28/drivers/deepseek/d25_selftest.ps1   # SELFTEST_RESULT=True，exit 0
pwsh -File tasks/day-v28/drivers/deepseek/verify_candidate.ps1 -Path <exe> -ExpectSha256 <sha> -ExpectArch x86-64 -Smoke   # OK exit0
```

## 源码改动（本线所有权 drivers）

- 新增 `tasks/day-v28/drivers/deepseek/verify_candidate.ps1`、`d25_selftest.ps1`。
