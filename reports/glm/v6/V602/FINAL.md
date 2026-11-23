# V602 · G261–G290 最终报告（API 请求编辑和保存工作流）

## 环境

- 分支 `v6-glm`；基线 `v6-ui-baseline`（8ae23c8）；c494e38 祖先 ✓；起 `v6-V602-start`（=8ae23c8）→ **终 `v6-V602-end`**
- 本机 Windows 11、Go（windows/amd64）、96 DPI 实机 + 模拟 120/144；全部 Demo/回环夹具数据
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**（跨线接线项按契约移交 Codex，处理器/绘制已直测）

## 本包产品改动（GLM 所有权内）

| 文件 | 改动 |
| --- | --- |
| `app_windows.go`（apiState +1 字段） | `orphanDraft *apiRequestSpec`（最小共享字段 diff，见 INTEGRATION） |
| `api_ops_windows.go` | G263 未挂靠草稿（remember/addAPIRequest 继承）；apiAppendAPI/apiBackspace 支持 pkey/pval；apiHeaderDeleteAt/apiParamEditBegin/apiParamDeleteAt/apiParamAddRow 处理器 |
| `ui_v6_modules_api_edit_windows.go`（新增） | 参数模型：apiParseParams/apiApplyParams（保序、重复键、裸键、转义往返）/apiParamEdit/Delete/Add |
| `paint_api_windows.go` | 参数表命中（api-pkey/pval/pdel/padd + 编辑高亮）；URL 焦点末尾光标绘制；保存命中按 `activeRequestSpec` 门控 |

## 30 轮结果（详见 PROGRESS.csv；检查点 70a63f6、07021fc）

- G261–G265：关系矩阵、样本集、草稿归属修复（无选中编辑不再丢失、新建继承）、焦点保持、检查点
- G266–G270：URL 末尾光标 + rune 退格、参数模型与增删改（转义往返）、请求头删除+遮蔽、正文原值发送、宽/窄/深色截图
- G271–G275：空路径（自动首建）、保存门控、存量重开（D62/apicfg Reload）、同名/多环境、持久化日志
- G276–G280：变量提示（参数行原样+解析预览+缺失徽标）、环境切换不触快照、认证弹窗恢复（D57/D58）、回环套件（D60/D31/D32）、受保护兼容（D62）
- G281–G285：stacked 请求栏可达、响应浏览、键盘路由（含「点击先于打字」语义发现）、主题/DPI 保持、接线清单
- G286–G290：门禁全绿、证据、回环复验、待验清单、结项

## 命令与退出码

`go build ./...` 0；`go vet ./...` 0；`go test ./...` 0（16 包）；`-smoke`/`-paintprobe`/`-keyboardprobe` PASS；`CGO_ENABLED=0 GOARCH=amd64` OK。回环：D60 bearer/no-cred/basic/cancel/isolation、D31/D32 statuses/truncation/timeout/stale/audit-once、D62 protected save-reopen/cancel 全 PASS。

## 截图

shots/api-{wide,narrow,dark}-before.png（1440×900 / 800×600 / 深色）。参数编辑态与详情打开态的可视截图依赖跨线 dispatch 接线，合并后按 INTEGRATION 的 E2E 清单补拍。

## 待验

1. 需 Codex 接线（checks/G285-wiring.md #1–#4）：参数四动作 dispatch、打字路由 pkey/pval、Enter 进 URL 编辑、鼠标定位光标（列为后续）。
2. 真实 `-live` 授权环境下的 store 保存往返（本机以 D62/apicfg 套件覆盖）。
3. 实机 Win7/10/11 与真实 DPI（本机模拟）。
