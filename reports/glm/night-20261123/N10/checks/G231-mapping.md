# N10 · 检查记录汇总（G231/G255/G256/G258/G259）

## G231 · 五包提交与待验映射

| 包 | start→end | 轮次结果 | 关键交付 |
| --- | --- | --- | --- |
| N02 | 953467d→4ef68c4 | 29 PASS + G132 PARTIAL | 快照采收、API 阶梯收缩、工具条省略优先级、可达性（addFocus）、深色探针修复 |
| N04 | (N02-end)→789c514 | 29 PASS + G158 PARTIAL | 22 个交互回归、mock 收发/迟到守卫、指纹/重连/SFTP 语义、连接弹窗契约 |
| N06 | (N04-end)→100417b | 30 PASS | 4 处 addFocus 修复、标签去歧义、弹层 Tab 域、DPI 焦点矩形、IME |
| N08 | (N06-end)→27e85f2 | 30 PASS | 空侧栏新建入口修复、秘密不外显、恢复路径、传输/断开语义 |
| N10 | (N08-end)→(本包 end) | 见 CSV | 闭环走查、终版矩阵、所有权核对、Codex 清单 |

PARTIAL 保留：N02 G132（inv-*-pick dispatch）、N04 G158（下载原生对话框）。

## G255 · 证据检索索引（按场景）

| 场景 | 证据位置 |
| --- | --- |
| 五页浅色/深色终版 | N10/shots/final-*-{light,dark}.png（10 张） |
| 模拟 DPI | N10/shots/final-api-dpi120.png、final-assets-dpi144.png；N02/shots/dpi* |
| 紧凑/窄窗 | N10/shots/final-{api,assets}-compact.png；N02/N04 compact 组 |
| 异常/恢复 | N08/shots/api-err-dark、ssh-disconnected-dark、api-narrow-err、ssh-prompt-recovery |
| 状态预设 | N04/shots/api-{ok,err,timeout,404,auth}、ssh-{form,prompt,sftp,disconnected}、live-gate-ssh |
| 键盘探针 | N06/checks/G198-keyboardprobe.txt（6 模块×2 主题） |
| 单元回归 | 各包 ui_night_modules_nXX_windows_test.go（合计 60+ 测试） |

## G256 · 最终 Git 范围

- 产品代码改动（夜间累计）：`paint_api_windows.go`、`paint_modules_impl_windows.go`、`paint_ssh_windows.go`、`ui_v5_modules_assets_windows.go`、`ui_v4_modules_metrics_windows.go`、`ui_v4_modules_api_row_windows_test.go` 等 4 个 ui_v4 测试 + 5 个 `ui_night_modules_nXX_windows_test.go`。
- 非代码产物：`reports/glm/night-20261123/**`（五包 PROGRESS/FINAL/INTEGRATION/checks/shots）。
- 配置/服务层：零改动（internal/** 未触碰；go.mod/go.sum 未变）。
- 越界文件：零（8 个共享文件噪声已还原基线，交 Codex 裁决）。

## G258 · G111–G260 对账与 v5 后续归档

- 150 轮：N02 30 + N04 30 + N06 30 + N08 30 + N10 30，均有测试/文档/截图证据；每 5 轮组引用实际检查点 SHA。
- v5 快照后变化（2027cae/c85cf51）：已采收（G112）并归档（N02 checks/G139-harvest-status.md）。
- 未重复登记：各包遗留统一见 G259。

## G259 · Codex 收件清单（去重后最终版）

1. dispatch 补 `inv-kind-pick`/`inv-env-pick` 各 1 case（N02 G132；N10 G249 复验仍未接线，命中就绪）。
2. `onMouseWheel` 资产网格滚动路由（`asset-grid-scroll`）。
3. `paint_grid_windows.go:491` histrow add→addFocus。
4. onKeyDown Enter 白名单加 `api-reqtab`。
5. 8 个共享文件 gofmt/CRLF 噪声裁决（v5 遗留，夜间种子取基线版）。
6. 深色 paintprobe 修复归因复核（可选）。

真实未验收项（PARTIAL，2 项）：N02 G132、N04 G158。实机缺项：Win7/10/11、RDP、IME/SR、真实 125/150% DPI（全线以模拟证据替代）。
