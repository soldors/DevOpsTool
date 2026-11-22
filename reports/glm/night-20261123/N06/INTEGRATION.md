# N06 · 集成契约（G171–G200）

## 审查边界

- start：`night-20261123-N06-start`（= N04-end `789c514`）；end：`night-20261123-N06-end`。
- 审查：`git diff --name-status --no-renames night-20261123-N06-start...night-20261123-N06-end -- cmd/opstool`

## 文件清单

| 文件 | 状态 | 说明 |
| --- | --- | --- |
| `cmd/opstool/paint_ssh_windows.go` | 修改 | 可达性：主机行/会话标签/SFTP 四类命中 add→addFocus |
| `cmd/opstool/paint_modules_impl_windows.go` | 修改 | 可达性：追踪行 add→addFocus |
| `cmd/opstool/ui_v5_modules_assets_windows.go` | 修改 | 同名资产焦点标签 ` #N` 去歧义 |
| `cmd/opstool/ui_night_modules_n06_windows_test.go` | 新增 | 21 个键盘可达性回归（焦点链/弹层域/行进顺序/DPI 矩形/IME/去歧义） |
| `reports/glm/night-20261123/N06/**` | 新增 | PROGRESS.csv / FINAL / INTEGRATION / checks(4) / shots(2) |

## 接口与行为变化

- **行为变化（可达性修复）**：SSH 主机行/会话标签/SFTP 命中、追踪记录行进入 Tab 焦点链；同名资产标签唯一化。无动作 ID/签名变化。
- **语义澄清**：认证方式切换（dispatch api-auth-style）重置编辑位并清空草稿（既定策略，测试固化）；表单取消清空草稿（不保留）。

## 共享修改申请（累计 → checks/G199-shared-wiring.md）

1. `interaction_windows.go`：`inv-kind-pick`/`inv-env-pick` dispatch（N02）。
2. `interaction_windows.go`：`asset-grid-scroll` wheel 路由（N02/N06）。
3. `paint_grid_windows.go:491`：`histrow` add→addFocus（N06，1 行）。
4. `interaction_windows.go` onKeyDown Enter 白名单加 `api-reqtab`（N06，1 行）。
5. 共享文件 gofmt 噪声裁决；深色 paintprobe 归因复核（可选）。

## 复验命令

```powershell
cd D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui
go test ./cmd/opstool/ -run "TestN06" -v
go run ./cmd/opstool -render gdi -keyboardprobe
go run ./cmd/opstool -render gdi -theme dark -keyboardprobe
git diff --name-status --no-renames night-20261123-N06-start...night-20261123-N06-end -- cmd/opstool
```
