# V706 · G471–G500 最终报告（追踪、审计长列表与详情稳定性）

## 环境

- 分支 `v7-glm`；起 `v7-V706-start`（= V704-end）→ **终 `v7-V706-end`**；Windows 11 + Demo/合成 500 条样本
- 参考 R06：DevTools `history.go` @ 8970b93（checks/G472-devtools.md）
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**

## 本包产品改动（GLM 所有权内）

| 文件 | 改动 |
| --- | --- |
| `app_windows.go` | traceState/auditState +`filterKey`（筛选指纹，最小共享字段 diff） |
| `ui_v6_modules_trace_audit_windows.go` | `historyFilterKey` + `auditDetailPreview`（R06 historyStatementPreview 语义采纳） |
| `paint_modules_impl_windows.go` | 筛选指纹变更 → 页码归零（追踪：搜索/门槛；审计：搜索/模块） |
| `ui_v7_modules_trace_audit_windows_test.go`（新增） | 9 回归（500 条、绘制期选择、前插压力、DPI 收敛、窄窗隐藏命中、未知模块、合成秘密边界） |

## 30 轮要点（详见 PROGRESS.csv）

- G471–G475：三来源梳理、R06 对照、500 条夹具、绘制期选择、契约固定
- G476–G480：前插保持、无假 ID（全字段身份）、同值等价呈现、消失收起、组合稳定身份
- G481–G485：实际区域容量（防跳行）、DPI 收敛不越界、宽窗分页在主表列内、窄窗移除隐藏命中、关闭回焦链
- G486–G490：**筛选指纹归零（新功能）**、搜索/退格路由、零值 vs 缺省区分、长字段裁切+详情可读、合成秘密边界
- G491–G495：未知模块兼容、审计去重出证、追踪/审计标识区分、前插压力、500 条截图
- G496–G500：窗口入口步骤、共享行绘制契约、Codex 接线清单、敏感边界、结项

## 命令与退出码

`go test ./cmd/opstool/` 0；`go vet ./...` 0；`go test ./...` 16 包 ok；`-paintprobe` 1/1 PASS（另有一次窗口预热期 delta=1 的瞬态，复跑 3/3 PASS）；`-keyboardprobe` PASS。

## 截图

shots/trace-{light,dark,compact}.png、audit-{light,dark}.png、audit-dpi125.png + batch.ps1。

## 待验

翻页/详情 dispatch 接线后 E2E（G345 清单）；真实 DPI/深色重绘实机。
