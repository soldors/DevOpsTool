# night-v15 · GLM 夜间任务最终汇总

## 起止 SHA
- start: `166c72a`（night-v15-G1-start）
- end: HEAD（含全部 G1-G6 测试）

## 各项状态
| ID | 任务 | 状态 | 层级 |
| --- | --- | --- | --- |
| G1 | API 参数表和请求头端到端往返 | PASS | LOOPBACK |
| G2 | SSH PTY 缩放与双终端隔离 | PASS | STATE |
| G3 | 审计与追踪长列表操作 | PASS | STATE |
| G4 | API 响应边界与呈现 | PASS | STATE |
| G5 | SFTP 目录浏览代次与刷新 | PASS | STATE |
| G6 | 资产连接测试与表单恢复 | PASS | DISK |

## 分级汇总
**6 任务：6 PASS + 0 PARTIAL + 0 BLOCKED**

## 命令与退出码
`go test ./...` 0（16 包 ok）；`go vet` 0；探针 ×3 PASS；双架构 OK。

## 证据路径
`reports/glm/night-v15/{G1-G6}/RESULT.md` + `cmd/opstool/night_v15_followup_windows_test.go`（6 回归）

## 剩余环境缺项
1. 交互桌面：URL 鼠标点击定位光标（apiURLEditAt 已接线，需 mouse handler 传入 relX）
2. 目标设备：Win7 SP1 x64/x86 实跑、Win10、RDP、真实 125%/150% DPI、IME 实输、读屏器
