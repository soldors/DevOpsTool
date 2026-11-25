# G31-05 · 关窗恢复、实机补验与非 SQL 候选 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G31-05-full-suite.log

## 结论

同进程关停（三模块活跃→cancelWindowWork→运行表清空→冷重开审计）。前台实体输入/目标机需独占桌面——PARTIAL。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV31G5|TestNV31G10' -v` → exit 0。
