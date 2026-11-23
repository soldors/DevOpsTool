# night-v17 · GLM 夜间任务最终汇总

## 起止 SHA
- start: `9af2a42`（night-v17-G1-start）
- end: HEAD（含全部 G1-G10 测试）

## 各项状态
| ID | 任务 | 状态 | 层级 |
| --- | --- | --- | --- |
| G1 | API 环境变量预览与缺项门禁 | PASS | STATE |
| G2 | SSH 双会话指纹确认归属 | PASS | STATE |
| G3 | SFTP 双传输进度与单项取消 | PASS | STATE |
| G4 | 生产资产 TLS 与只读状态联动 | PASS | STATE+DISK |
| G5 | 审计存储故障与界面恢复 | PASS | STATE |
| G6 | API 方法切换与正文草稿边界 | PASS | STATE |
| G7 | SSH 终端文本显示与内容隔离 | PASS | STATE |
| G8 | 资产分类筛选和详情回焦 | PASS | STATE |
| G9 | 追踪耗时阈值和缺省值 | PASS | STATE |
| G10 | API 环境旧数据的秘密迁移与回滚 | PASS | DISK |

## 分级汇总
**10 任务：10 PASS + 0 PARTIAL + 0 BLOCKED**

## 命令与退出码
`go test ./...` 0（15 包 ok）；`go vet` 0；`gofmt -l` 空。

## 证据路径
`reports/glm/night-v17/{G1-G10}/RESULT.md` + `cmd/opstool/night_v17_followup_windows_test.go`（10 回归）

## 策略保持确认
只读/TLS/SSH 指纹确认/覆盖确认策略未变：变更指纹阻断不提供就地接受（G2）、生产强制 verify-full+只读（G4）、秘密仅凭据引用不落明文（G10）。

## 剩余环境缺项
1. 交互桌面：URL 鼠标点击定位光标、原生 GetSaveFileName 对话框前台操作
2. 目标设备：Win7 SP1 x64/x86 实跑、Win10、RDP、真实 125%/150% DPI、IME 实输、读屏器
