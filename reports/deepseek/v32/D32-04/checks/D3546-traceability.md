# D3546 · 验收日志定位：预枚举 / PID / 回调 / 操作 的对应关系
| 环节 | 日志行样例 | 文件 |
| 预枚举 | `PRE_ENUM pid=36752 rt=[42,854370,3,...]` | D3502-receiver.log |
| 归属 | `fixture hwnd=0x0D0962 pid=36752` | D3502-receiver.log |
| 属性回调 | `PROP#1 pid=36752 Name new="nav-1"`、`PROP#2 ... IsEnabled new=0` | D3502-receiver.log |
| 结构回调 | `STRUCT#1 pid=36752 type=1 rt=[42,854370,4,42] tick_ms=...` | D3502-receiver.log |
| 计数/判定 | `COUNTS prop=2 struct=3 focus=0`、`NONZERO_PROP_OR_STRUCT=1`、`EXIT` | D3502-receiver.log |
| 负面 | `FAIL fixture window not found`（exit=4） | D3504-negative.log |
| 产品树 | `ROOT ... rt=[42,1443716] bounds=[287,176,1420,843]` + 10 CHILD | D3507-dump-tree.log |
| 坐标 | 窗口 `[287,176,1420,843]` = ROOT bounds；移动后 `[487,296,1620,963]` | D3521-3525-coords.log |
结论：一次验收可在同一组日志中串联“预枚举→PID/HWND→回调→操作终态”。
<!-- reopen 3546 -->
