# N08 · 集成契约（G201–G230）

## 审查边界

- start：`night-20261123-N08-start`（= N06-end `100417b`）；end：`night-20261123-N08-end`。
- 审查：`git diff --name-status --no-renames night-20261123-N08-start...night-20261123-N08-end -- cmd/opstool`

## 文件清单

| 文件 | 状态 | 说明 |
| --- | --- | --- |
| `cmd/opstool/paint_api_windows.go` | 修改 | **1 处产品修复**：空侧栏（contentHeight==0）保留「新建请求」入口与命中 |
| `cmd/opstool/ui_night_modules_n08_windows_test.go` | 新增 | 22 个异常/恢复回归 |
| `reports/glm/night-20261123/N08/**` | 新增 | PROGRESS.csv / FINAL / INTEGRATION / checks / shots(4) |

## 接口与行为变化

- **行为修复**：API 侧栏为空（无集合或搜索无结果）时仍可新建请求（此前入口随集合行消失）。
- 无新增动作 ID、无签名变化。

## 语义澄清（测试固化）

- pending 跨模块/选择切换保留，归属 API 页；sendID+viewID 双守卫丢弃迟到响应（N04 G148 复验）。
- demo 关 SFTP 抽屉保留传输态（live 走 sftpCancel 取消）；断开不丢抽屉/输入状态。
- 认证/凭据失效错误文本不回显秘密；请求/响应头 secret 标记驱动遮蔽。
- 追踪「暂无本地查询记录」（数据空缺）vs「暂无匹配查询」（筛选无结果）vs 审计「暂无记录」三文案分立。

## 共享修改申请

维持 N06 checks/G199-shared-wiring.md 的 6 项清单，本包无新增（G229 去重确认）。

## 复验命令

```powershell
cd D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui
go test ./cmd/opstool/ -run "TestN08" -v
go test ./...
go run ./cmd/opstool -render gdi -smoke
git diff --name-status --no-renames night-20261123-N08-start...night-20261123-N08-end -- cmd/opstool
```
