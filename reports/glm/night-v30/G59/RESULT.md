# G59 · 关窗审计与临时文件 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G59-run.log

## 结论（经正常路由的审计验证 + cancelWindowWork 回收）

- **路由口径**：`TestNV30G1RealTerminalToAudit` 使用 makeAnchorWindow + initLive + `d.sshLive.trust.Confirm` + 真实 `connectSSH` → 正常路由的审计写入方（`audit.RecordForSFTPAsset` → JSONL）。
- **三终态 per TransferID 唯一**：succeeded / canceled / failed（10MB 中途断连）各审计一次，零重复。
- **迟到旧 ID 零写入**：已删除归属的旧 TransferID running 重放 → 零审计写入。
- **关停**：cancelWindowWork → 运行表清空 → 审计行保留 → 冷重开一致。
- **旧目标保护**：拒绝覆盖下原文件字节不变；接受覆盖下哈希=源。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G1RealTerminalToAudit' -v` → exit 0。

## 补测条件

真机 WM_CLOSE 实体按键（cancelWindowWork 等价已取证；day-v22 G2 真机驱动 109ms exit 0 佐证）。
