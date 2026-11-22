# N04 · 集成契约（G141–G170）

## 审查边界

- start：`night-20261123-N04-start`（= N02-end `4ef68c4`）；end：`night-20261123-N04-end`。
- 审查：`git diff --name-status --no-renames night-20261123-N04-start...night-20261123-N04-end -- cmd/opstool`

## 文件清单

| 文件 | 状态 | 说明 |
| --- | --- | --- |
| `cmd/opstool/ui_night_modules_n04_windows_test.go` | 新增 | 22 个交互回归（动作矩阵/集合导航/编辑态/mock 收发/迟到守卫/认证弹窗/脱敏/SSH 表单指纹重连/SFTP 归属与中文目录/门槛循环/旧历史封顶/资产空态/连接弹窗契约/DPI 等比/深色矩阵） |
| `cmd/opstool/ui_night_modules_n02_windows_test.go` | 修改 | 新增 `nightResetSSH` 助手（清预置演示会话） |
| `reports/glm/night-20261123/N04/**` | 新增 | PROGRESS.csv / FINAL / INTEGRATION / checks / shots(16) |

**产品代码零改动**：本包全部为回归验证与证据；仅测试文件新增。

## 接口与行为

- 无新增动作 ID、无签名变化、无行为变化（纯回归包）。
- 记录的实现事实（供后续包引用）：
  - demo mock 错误响应无 errKind（live 桥才有分类）。
  - SFTP 下载启动依赖原生另存为对话框；demo 关抽屉保留传输态，live 关抽屉走 sftpCancel 取消。
  - SFTP 目录迟到事件由 `onLiveBrowseDone` 的 uiID+sftpGen 双守卫丢弃。
  - `newSSHState` 预置 1 个已连接演示会话（首启可用）。
  - 连接弹窗动作集：conn-field/conn-env/conn-tls/conn-readonly/conn-save/conn-test。

## 共享修改与建议（累计，未变化部分不重复）

1. `inv-kind-pick` / `inv-env-pick` dispatch 2 case（N02 G132，仍待）。
2. `asset-grid-scroll` wheel 路由建议（仍待）。
3. 8 共享文件 gofmt 噪声裁决（仍待）。
4. 深色 paintprobe 归因复核（可选）。

## 复验命令

```powershell
cd D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui
go test ./cmd/opstool/ -run "TestN04" -v
go test ./...
go run ./cmd/opstool -render gdi -smoke
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
go run ./cmd/opstool -render gdi -theme dark -keyboardprobe
git diff --name-status --no-renames night-20261123-N04-start...night-20261123-N04-end -- cmd/opstool
```
