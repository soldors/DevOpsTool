# C3600 末包封存与整线机检清单

## 封存内容

- C33-05 `PROGRESS.csv`：50 行，C3551–C3600。
- C33-05 `FINAL.md`、`INTEGRATION.md`。
- 整线 `reports/core/v33/FINAL.md`。
- 独立联合夹具、失败复现脚本、权限/脱敏说明、消费者契约 JSON。
- 本地 amd64/x86 候选；源码 SHA、PE、SHA256、工具链与冒烟结果见 `C3592-candidate-source.md`。
- 生产修复仅限 Core 所有权；共享入口、依赖、其他线路代码未修改。

## 最终回归

- 全量非缓存回归：19 个包、1,509 个命名 pass、1,504 个唯一测试名、0 fail；`C3600-full-regression.jsonl`。
- Vet：退出 0，无诊断；`C3600-vet.txt`。
- 独立 live 联合夹具：42 个命名 pass、0 fail；`C3596-independent-fixture.jsonl`。
- Race：7 包 444 个命名 pass；x86：7 包 444 个命名 pass。
- PG15.3/PG16.3 二进制版本、SHA256 与 PE 见 `C3591-pg-binaries.md`。

## 机检命令

在 Core 工作树执行：

```text
pwsh -NoProfile -File tasks/long-run-v33/status.ps1 -Agent Core -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v33" -RequireComplete
```

封存标签：`v33-C33-05-end`。首次机检已通过，标签 SHA 为 `bf0800ecf2d78cf2aacaceeda3360af3afa347a2`；最终文档提交后标签同步到新 HEAD 并再次执行同一机检。

## 保留缺口

- C3535 Win7 TARGET 为 PARTIAL，无授权目标机。
- 前台文件对话框、结果网格、剪贴板、真实外部 PostgreSQL、生产 TLS 与独立目标机未验证。
- 未推送、合并、部署或分发。
