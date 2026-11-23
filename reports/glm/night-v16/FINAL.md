# night-v16 · GLM 夜间任务最终汇总

## 起止 SHA
- start: `69c447e`（night-v16-G1-start）
- end: HEAD（含全部 G1-G6 测试）

## 各项状态
| ID | 任务 | 状态 | 层级 |
| --- | --- | --- | --- |
| G1 | API 认证弹窗引用保存与失败恢复 | PASS | STATE |
| G2 | SSH 主机表单写入与重开 | PASS | STATE+DISK |
| G3 | 审计从真实事件到模块详情的归因 | PASS | LOOPBACK+STATE |
| G4 | 双回环 TLS 重定向的认证边界 | PASS | LOOPBACK |
| G5 | SFTP 目标路径异常与可恢复下载 | PASS | LOOPBACK |
| G6 | API 集合筛选与草稿身份一致性 | PASS | STATE |

## 分级汇总
**6 任务：6 PASS + 0 PARTIAL + 0 BLOCKED**

## 命令与退出码
`go test ./...` 0（15 包 ok）；`go vet` 0。

## 证据路径
`reports/glm/night-v16/{G1-G6}/RESULT.md` + `cmd/opstool/night_v16_followup_windows_test.go`（6 回归）

## 剩余环境缺项
1. 交互桌面：URL 鼠标点击定位光标、原生 GetSaveFileName 对话框前台操作
2. 目标设备：Win7 SP1 x64/x86 实跑、Win10、RDP、真实 125%/150% DPI、IME 实输、读屏器
