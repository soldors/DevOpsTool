# G111 · 夜间 HEAD 与 v5 快照核对登记

执行时间：2026-11-23（夜间线开工轮）。
命令：`git branch --show-current` → `night-20261123-glm`；`git rev-parse HEAD` → `953467d`（= `night-20261123-glm-base`）；工作区干净（无跟踪改动）。

## 1. 快照与种子核对

| 项 | 结果 |
| --- | --- |
| 快照采集点 | v5-handoff：glm HEAD `6b818d0`，补记至 `a0483fb`（`glm-a0483fb-committed.patch`，基线 `276f5fe`） |
| 夜间种子 `953467d` | 由 Codex 从 `a0483fb` 提取 10 个 GLM 本方路径（paint_api / paint_modules_impl / paint_ssh / ui_v4_metrics / ui_v5_assets + 4 个 ui_v4 测试 + v5 PROGRESS） |
| 种子 vs `a0483fb` 差异 | 仅 8 个非本方文件（api_live/d56_test/font/ime/main/paint_probe/regression_test/ssh_live）在 a0483fb 带有 gofmt+CRLF 噪声，种子取基线版本——与 v5 最终分支处理一致 |
| `git apply --check glm-a0483fb-committed.patch --include=ui_v5_modules_assets_windows.go` | 报 "already exists"：种子已含该文件，无需再接 |

## 2. 旧 v5 分支快照后新增提交登记（a0483fb → c85cf51）

| 路径 | 去向 |
| --- | --- |
| `cmd/opstool/ui_v5_modules_windows_test.go`（新增，7 个 v5 回归测试） | **采纳**：G112 后接入夜间线（v5 提交 2027cae） |
| `cmd/opstool/ui_v5_modules_assets_windows.go`（assetCardGrid 提取重构，行为等价） | **采纳**：G112 后接入夜间线（v5 提交 2027cae） |
| `reports/glm/v5/{FINAL,INTEGRATION,PROGRESS}.md` + `shots/`（22 图+脚本） | **采纳**：作为 v5 交收参考保留在旧分支；夜间报告按契约写入 `reports/glm/night-20261123/N02/`，不复制旧报告 |
| 8 个非本方共享文件还原基线 | 与种子一致；**跨线待裁决**项维持 v5 INTEGRATION 已登记内容（Codex 裁决 gofmt 噪声与 2 个 dispatch case） |
| 旧分支未跟踪 `opstool.exe` | **构建产物**：不接入，留在旧工作树现场 |

## 3. 跨线/待验项带入 N02

1. `inv-kind-pick` / `inv-env-pick` dispatch 未接线（interaction_windows.go 归 Codex）→ G131/G132 复现与申请。
2. 深色 paintprobe blank-cursor delta=1（基线 276f5fe 预存）→ G138 复跑分类。
3. 资产卡片无滚轮路由（共享 onMouseWheel）→ G133 验证与申请。
4. 实机 Win7/10/11、RDP、真实 125/150% DPI 缺条件 → 全包以模拟 DPI + 探针替代（PARTIAL 记录）。
