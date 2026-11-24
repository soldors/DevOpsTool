# G5 · 三模块同窗关停及冷重开 · RESULT

Status: PASS

Evidence: INJECT|checks/G5-run.log
Evidence: LOOPBACK|checks/G5-run.log

## 结论（同一进程内三模块同时活跃）

- **SSH 在线**：fxtest 回环连接（已连接 + echo ready）。
- **API in-flight**：运行表 runs[1] 在位（慢端点 30s）→ cancelWindowWork 回收后清空。
- **SFTP 可用**：fxtest 回环 + 信任确认 → 下载入口可达。
- **关停**：cancelWindowWork → 运行表清空（异步轮询通过）→ SSH 会话状态已记录。
- **冷重开**：audit 读回 ≥1 行。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV29G5ThreeModuleSameWindowClose' -v` → exit 0。

## 补测条件

真实 WM_CLOSE 窗口关停（注入层已覆盖回收逻辑；真机 WM_CLOSE 由 day-v22 G2 真机驱动承载）。
