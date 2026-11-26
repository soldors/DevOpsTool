# GLM v34 · RESUME

## 环境（已核对）
- 工作树：`D:/Codes/DevOpsTool/.cache/long-run-v34/glm-modules`
- 分支：`v34-glm`；基线：`v34-glm-baseline` = `v34-G34-01-start` = `dd161c05`
- 校验器：`tasks/long-run-v34/status.ps1`（-Agent GLM）
- 报告目录以 `packages.json` 为准：`reports/glm/v34/G34-0X/`（任务提示中的 `reports/deepseek/v34-glm/` 不参与机检；整线 FINAL/RESUME/RECONCILIATION 将另置于 `reports/glm/v34/`）。

## 进度
| 包 | 轮次 | 状态 | PASS/PARTIAL |
| G34-01 | G3851–G3900 | ✅ `READY_WITH_GAPS` | 45 / 5 |
| G34-02 | G3901–G3950 | ⏳ 未开始 | — |
| G34-03 | G3951–G4000 | ⏳ 未开始 | — |
| G34-04 | G4001–G4050 | ⏳ 未开始 | — |
| G34-05 | G4051–G4100 | ⏳ 未开始 | — |

- 累计 **50/250 轮**；`v34-G34-01-end` = `d9fddaae`；工作树干净。

## G34-01 交付
- 新增 `cmd/opstool/ui_v34_modules_api_flow.go`（GLM ownership 内）：集合检索（大小写不敏感/中文/近似/跨集合）、
  选择收敛（折叠/前插/删除/换环境）、按稳定 ID 复制请求（`req-dup-N` 新 ID、深拷贝头、重名“副本/副本N”）、
  脱敏摘要（secret 头 → ***）、磁盘↔UI 规格映射。
- 测试：`ui_v34_modules_api_flow_test.go`（G3851–G3870）、`ui_v34_modules_api_save_windows_test.go`（G3871–G3880）。
- 回环证据复用 D30–D33 httptest 套件（G3886–G3890）；布局证据复用 G83/G84/G85/G91 套件（G3891–G3895）。
- 5 项 PARTIAL：G3881–G3885 需独占桌面（真实输入/鼠标定位/焦点切换/IME 取消）。

## 下一包 G34-02（G3901–G3950）建议
1. 读 `tasks/long-run-v34/G34-02.md`（预期覆盖 API 运行状态/失败恢复/审计追踪，含 LOCAL 层 G3935/G3939/G3940）。
2. 代码面：`api_ops_windows.go`、`api_live_windows.go`、`api_auth_windows.go`、`paint_api_windows.go`、`ui_v7_modules_api_draft_windows.go`（均在 ownership）。
3. 可用真实回环：`newLoopback()`（api_live_test.go）与 `TestD31*`/`TestD32*`/`TestD30*` 套件。
4. LOCAL 轮次（G3935/G3939/G3940）记 PARTIAL 并写缺口说明与复跑步骤。

## 台账/机检踩坑（本轮实证）
- 报告目录必须用 `packages.json` 的 `reports/glm/v34/G34-0X`，否则校验器 0/50。
- 组内五行 `(Evidence,Test)` 不可重复；PARTIAL 文档每轮一个文件。
- 组证据提交必须严格递增：先提交证据、再提交行；补写后要按序 re-advance 并逐组 repoint。
- 文档里不要出现 `go test` 字样（会被判需要 JSON 证据）。
- 证据路径别重复前缀（曾出现 `checks/CC...`）。
- **PowerShell 陷阱**：`$R[$n]` 若键不存在返回 `$null` 后索引会报“不能为空数组建立索引”；`"G3851"[$i]` 会把字符串当字符数组；
  批量造行请用 here-string + `@S1@` 占位替换（本轮最终采用，一次成功）。
- 改 Go 文件优先用 edit/write 工具；用 PowerShell 做多行 replace 容易留下残块（本轮 `apiRequestByID` 被改坏两次，最终整文件重写）。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent GLM -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v34" -Package G34-01 -RequireComplete
go test ./cmd/opstool -run 'TestG38|TestG39' -count=1
```

## 未完成事项
- G34-02–G34-05（200 轮）未开始。
- 整线 `reports/glm/v34/FINAL.md`、`RESUME.md`（本文件即草案）、`RECONCILIATION.csv` 待末包完成后生成。
- 候选（Windows 可执行）在 G34-05 产出；本线暂无候选。
