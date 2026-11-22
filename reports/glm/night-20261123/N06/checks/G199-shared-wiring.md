# G199 · 共享输入接线归档（N06 累计）

| # | 路径 | 现状 | 期望 | 复现 | 最小改法 | 来源轮次 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `interaction_windows.go` dispatch | `inv-kind-pick`/`inv-env-pick` 未接线（no-op） | 分类/环境行点击直接设置筛选 | 资产页点「数据库」行无反应 | 各加 1 case（N02 INTEGRATION 附代码） | N02 G131/G132 |
| 2 | `interaction_windows.go` onMouseWheel | 无资产网格路由 | 卡片超首屏可滚 | 24 资产仅显示容量数 | 模块 case 仿 API 侧栏滚动（建议动作 `asset-grid-scroll`） | N02/N06 G192 |
| 3 | `paint_grid_windows.go:491` | `histrow` 用 `hits.add` | 行可 Tab 聚焦 + Enter 打开详情 | 审计行 Tab 不可达 | `add` → `addFocus`（1 行改动） | N06 G187/G190 |
| 4 | `interaction_windows.go` onKeyDown Enter 白名单 | `api-reqtab` 不在列表 | 子标签 Tab 后 Enter 可切 | Tab 到「请求头」标签 Enter 无效 | 白名单加 `api-reqtab`（1 行） | N06 G175 |
| 5 | 8 个共享文件 gofmt/CRLF 噪声 | 夜间种子取基线版 | Codex 统一裁决 | `git diff v5-ui-baseline a0483fb -- <file>` | 归一化提交或忽略 | v5 交接 |
| 6 | 深色 paintprobe 归因 | 夜间 HEAD PASS（基线 FAIL） | 确认修复归因 | `git worktree` 基线复跑 | 复核记录 | N02 G138 |

## 屏幕阅读器（G198 记录）

- 本环境无 NVDA/JAWS/VoiceOver 实测条件；替代证据 = 焦点链标签唯一且非空（G171/G189）+ 焦点矩形最小尺寸（G180）+ 探针 blank_labels=0。
- 待实机项：SR 焦点播报顺序、命中矩形语义化命名审核。
