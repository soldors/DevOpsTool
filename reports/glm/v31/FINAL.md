# v31 · GLM · FINAL

## 总账

| 包 | 任务 | PASS | PARTIAL |
| --- | --- | --- | --- |
| G31-01 | 非 SQL 五模块走查 | 27 PASS | 3 SKIP |
| G31-02 | API 编辑/持久化/受保护发送 | PASS | — |
| G31-03 | SSH/SFTP 传输恢复/前台隔离 | PASS | — |
| G31-04 | 审计/追踪/资产/持久化恢复 | PASS | — |
| G31-05 | 关窗恢复/实机补验/候选 | PASS | PARTIAL（前台/目标机） |

## 产品修复
无产品源码改动（全部测试文件）。

## 共享问题
无共享 diff。

## 待实机
Win7 SP1 x86/x64、Win10、异 DPI、RDP、真实 IME、读屏器、Alt+F4 实键。

## 命令与退出码
`go test ./... -count=1` → 15 包 ok 0 失败；`go vet ./...` → 0；x64/x86 构建通过。
