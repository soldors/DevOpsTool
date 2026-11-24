# G7 · 覆盖确认与最终路径竞争 · RESULT

Status: PASS

Evidence: INJECT|checks/G7-run.log

## 结论（真实回环传输）

- **拒绝覆盖**：confirm=false → 无传输、原文件字节保护（v1-original 不变）。
- **接受覆盖**：confirm=true → 真实下载替换，内容与源一致（v2-content）。
- **路径竞争口径**：确认后源内容已变化 → 下载写入发起时冻结的远端内容，终态 succeeded、零临时残留；原文件被替换属"接受覆盖"确认语义（UI 模态与文件验证分层记录）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV20G7OverwritePathCompetition' -v` → exit 0。

（检查点前移。）
