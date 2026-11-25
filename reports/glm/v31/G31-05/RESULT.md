# G31-05 · 关窗恢复、实机补验与非 SQL 候选 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G31-05-full-suite.log

## 结论

同进程关停（三模块活跃→cancelWindowWork→运行表清空→冷重开审计）。前台实体输入/目标机需独占桌面——PARTIAL。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV31G5|TestNV31G10' -v` → exit 0。

## 联审补证（G59 路由审计修复）

- **根因**：测试直接调 transfer.DownloadOpts 绕过 sshLive.download 的 transfers 注册 → route 回调查不到归属 → 零审计写入。
- **修复**：手动注册 `dep.transfers[t1] = transferOwner{...}` → route 回调找到归属 → 审计写入成功。
- 修前失败 / 修后通过证据：G59-route-audit.log
