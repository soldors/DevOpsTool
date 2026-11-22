# GLM · 原型简化（非 SQL 五页）进度

- Agent：GLM / ZCode（原生 UI）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui`
- 分支：`v5-glm-ui`；基线 SHA：`276f5fe`（`v5-ui-baseline`，含 `038f2af`）；Go 1.26.1；Windows 11；CGO_ENABLED=0
- 所有权：`cmd/opstool/{paint_api,paint_ssh,paint_modules,paint_modules_impl,api_auth,conn_dialog,ui_v4_modules_api_nav,ui_v4_modules_metrics}_windows.go` 与既有 `ui_v4_modules_*_windows_test.go`
- 验收依据：`tasks/long-run-v5/acceptance.md`（原型简化删减清单）+ `docs/ui-design-spec.md`

| 轮次 | 状态 | 修改文件 | 命令/证据 | 发现 |
| --- | --- | --- | --- | --- |
| 基线 | 已核对 | — | `go build ./...`；`go test ./cmd/opstool/` | 0；基线含 v4 全部样式与测试 |
| R1 API | 完成 | `paint_api_windows.go`（去页头；侧栏顶部环境下拉；请求行=方法/URL/发送或取消/保存；详情入口移响应标签行；apiDetailsRect 整高；取消合并到请求行）+ 3 个 ui_v4 测试按新锚点更新 | `go test ./cmd/opstool/`=ok；`go vet`=0 | ctx 0x0、侧栏整高 820、发送 84/保存 64；窄面板 <268 保存整体隐藏（焦点/命中撤下） |
| R2 SSH | 完成 | `paint_ssh_windows.go`（去掉大标题+说明行，live 门禁空态就地占满） | `go test ./cmd/opstool/`=ok | 主机列表/会话条/终端/SFTP 抽屉不动 |
| R3 追踪 | 完成 | `paint_modules_impl_windows.go`（去页头与说明带；单行=搜索+门槛+「数据来源：本地执行记录」右对齐标注） | `go test ./cmd/opstool/`=ok | 选中行仍走 inspector 详情 |
| R4 审计 | 完成 | 同文件（去页头；单行=搜索+模块筛选） | `go test ./cmd/opstool/`=ok | 无统计卡/趋势假数据 |
| R5 资产 | 完成 | 新增 `ui_v5_modules_assets_windows.go`（左侧搜索/分类/环境+底部新建连接；右侧卡片总览，窄自动单列）；`paintAssets` 改两栏；常量 `uiV5AssetsSidebar=210`；旧 `paintAssetTable` 保留供回归 | `go test`/`vet`=ok；paintprobe PASS；keyboardprobe PASS（资产 focus_regions=27 blank=0） | 新动作 `inv-kind-pick`/`inv-env-pick` 需 Codex 在 interaction_windows.go 加 dispatch case（各 1 行）；卡片超可视高度截断（与表格一致），wheel 滚动为跨线建议 |
| R6 回归 | 完成 | `ui_v5_modules_windows_test.go`（7 测试）；G81/G84/G91/G109 锚点更新；`assetCardGrid` 提取 | `go test ./cmd/opstool/`=ok | 深色 paintprobe delta=1 为基线预存（276f5fe 复现） |
| R7 收尾 | 完成 | 非本方文件还原基线（预置 gofmt/CRLF 噪声）；FINAL/INTEGRATION；截图 22 张 | build/vet/test=0；smoke PASS；paintprobe/keyboardprobe PASS；x64/x86 OK | 截图含 before/after、深色、紧凑、DPI、指纹/SFTP/认证状态 |
