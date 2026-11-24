# G3 · 真实 SFTP 同路径竞争 · RESULT

Status: PASS

Evidence: INJECT|checks/G3-run.log
Evidence: LOOPBACK|checks/G3-run.log

## 结论（真实回环传输 + Windows 路径竞争）

- **未授权覆盖 + 提交前竞争**：选址函数调用时点取证（createdDuringSelect）→ 确认=否 → 无传输、原文件字节保护。
- **已授权覆盖 + 目标独占占用**（CreateFileW share=0 独占句柄）→ 传输失败终态 `写入目标文件失败，原文件未改动`（SSH 适配器 no-replace 行为）→ 解锁核对原文件字节不变。
- **解除占用重试** → 成功、内容与源一致、零临时残留。
- 传输 ID 独立、屏障前后时点记录于日志。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV21G3SamePathCompetition' -v` → exit 0。
