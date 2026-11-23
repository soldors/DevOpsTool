# night-v14 · GLM 补测最终汇总

## 起止 SHA
- start: `3af770e`（night-v14-G1-start）
- end: `1dd87c6`（含全部 G1-G6 测试与证据）

## 各项状态
| ID | 任务 | 状态 | 层级 |
| --- | --- | --- | --- |
| G1 | SFTP 原生另存为与断线恢复 | PARTIAL | LOOPBACK+INJECT 全 PASS；原生对话框需前台 |
| G2 | API 请求真实编辑与重开 | PARTIAL | DISK+LOOPBACK 全 PASS；URL 点击需前台 |
| G3 | 跨模块真实进程关窗 | PARTIAL | INJECT+STATE 全 PASS；WM_CLOSE/Alt+F4 需前台 |
| G4 | 受保护 API 回环及故障恢复 | PASS | LOOPBACK+DISK |
| G5 | SSH/SFTP 双会话资源回收 | PASS | LOOPBACK |
| G6 | 资产迁移与审计持久化 | PASS | DISK |

## 分级汇总
**6 任务：3 PASS（G4/G5/G6）+ 3 PARTIAL（G1/G2/G3 需前台/桌面）+ 0 BLOCKED**

## 命令与退出码
`go test ./...` 0（16 包 ok）；`go vet` 0；探针 ×3 PASS；双架构 OK。

## 证据路径
`reports/glm/night-v14/{G1-G6}/RESULT.md` + `cmd/opstool/night_v14_followup_windows_test.go`（8 回归）

## 剩余环境缺项
1. 交互桌面：SFTP 原生对话框前台操作、URL 鼠标点击定位、WM_CLOSE/Alt+F4 关窗
2. 目标设备：Win7 SP1 x64/x86 实跑、Win10、RDP、真实 125%/150% DPI、IME 实输、读屏器
3. 真实外部主机：SSH/PostgreSQL（回环已全覆盖）
