# G139 · GLM 快照采收与后续状态

## 采收路径（夜间 N02 实际接入）

| 来源 | 路径 | 去向 | 来源提交 |
| --- | --- | --- | --- |
| v5 快照（种子 `953467d`） | 10 个 GLM 本方路径（paint_api/paint_modules_impl/paint_ssh/ui_v4_metrics/4 个 ui_v4 测试/ui_v5_assets/PROGRESS） | 夜间基线已预置，直接可用 | `a0483fb` |
| v5 快照后新增（`a0483fb`→`c85cf51`） | `cmd/opstool/ui_v5_modules_windows_test.go` | **采纳**：`git checkout c85cf51 -- <file>`（G112） | `2027cae` |
| v5 快照后新增 | `cmd/opstool/ui_v5_modules_assets_windows.go`（assetCardGrid 提取） | **采纳**：同上（G112） | `2027cae` |
| v5 快照后新增 | `reports/glm/v5/*`（FINAL/INTEGRATION/22 截图/脚本） | **采纳**：留旧分支作 v5 交收参考；夜间报告独立写入 `reports/glm/night-20261123/N02/` | `c85cf51` |
| 旧分支未跟踪 | `opstool.exe` | **构建产物**：不接入 | — |
| 8 个共享文件 gofmt/CRLF 噪声 | api_live/d56_test/font/ime/main/paint_probe/regression_test/ssh_live | **跨线待裁决**：夜间种子已取基线版本，与 v5 最终处理一致；Codex 统一裁决 | — |

## 夜间 N02 自身新增/修改（相对 N02-start `953467d`）

| 文件 | 变更 | 轮次 |
| --- | --- | --- |
| `cmd/opstool/paint_api_windows.go` | 请求行阶梯收缩 + URL 压缩间隙修复 | G114/G115/G120 |
| `cmd/opstool/paint_modules_impl_windows.go` | traceToolbarRects/auditToolbarRects 省略优先级 | G126/G129 |
| `cmd/opstool/ui_night_modules_n02_windows_test.go` | 新增 14 个夜间回归（headless paint 命中测试范式） | G114-G135 |
| `cmd/opstool/ui_v4_modules_api_row_windows_test.go` | 窄面板断言更新为阶梯收缩锚点 | G114 |
| `reports/glm/night-20261123/N02/**` | PROGRESS.csv、checks/、shots/（29 张） | 全程 |

## 剩余变更（留给后续包/Codex）

1. `inv-kind-pick`/`inv-env-pick` dispatch（Codex）→ N02 G132 PARTIAL；接线后 TestN02G131 自动转为生效验证。
2. 资产卡片滚轮路由（Codex 建议 `asset-grid-scroll`）→ N04 可引用。
3. 实机 Win7/10/11、RDP、真实 125/150% DPI → 全线待验，模拟证据已留（dpi120/dpi144 组）。
4. 新建连接弹窗 headless 打开路径未在单测覆盖（需真实子窗创建）→ N06 键盘可达包用探针补验。
