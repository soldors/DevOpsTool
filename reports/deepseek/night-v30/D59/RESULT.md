# D59 · 离线候选重跑 · RESULT

Status: PASS

Evidence: LOCAL|checks/D59-offline.log

## 结论

- 离线候选校验脚本 `tasks/night-v30/drivers/deepseek/verify_offline.ps1`（本线 drivers，只读）：隔离临时目录构建候选并校验 存在/SHA256/架构/冒烟(`-Smoke`)，诊断分码 MISSING(3)/HASH_MISMATCH(4)/ARCH_MISMATCH(5)/SMOKE_FAIL(6)/OK(0)。
- **实测**：候选(标准 x64，SHA `550F9663…D14C4`，与 D29 一致) → `OK` exit0；篡改期望哈希 → `HASH_MISMATCH` exit4；缺失路径 → `MISSING` exit3；`SELF=True`。
- 结论：离线只读校验可区分干净启动/哈希/缺失，异常定位明确——基线正确。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；PowerShell 7；隔离临时目录。

## 已验（LOCAL，`checks/D59-offline.log`）

- OK/HASH_MISMATCH/MISSING 三分码 + SELF=True。

## 参考（R09 候选交付）

- 参考 R09 离线候选校验；采纳：SHA/架构/冒烟 + 诊断分码。

## 命令与退出码

```
go build -o <tmp>/ops.exe ./cmd/opstool
pwsh -File tasks/night-v30/drivers/deepseek/verify_offline.ps1 -Path <tmp>/ops.exe -ExpectSha256 <sha> -ExpectArch x86-64 -Smoke   # OK exit0
```

## 源码改动（本线 drivers 所有权）

- 新增 `tasks/night-v30/drivers/deepseek/verify_offline.ps1`。
