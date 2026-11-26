# DeepSeek v34 · RESUME

## 状态
- 分支 `v34-deepseek`，基线 `v34-deepseek-baseline` = `dd161c05`。
- **D34-01 完成**：`-Package D34-01 -RequireComplete` = `READY_WITH_GAPS 50/50 PASS=40 PARTIAL=10`，end `b0f905ac`（= `v34-D34-02-start`）。
- **D34-02 … D34-05 未开始**（各 0/50），下一轮 **D3901**。
- 工作树干净。

## D34-01 交付
1. 新增 `cmd/opstool/ui_v34_sql_preview_windows.go`：`v34ObjectMetaFor`（限定名 + 列概览模型）、`v34PreviewSQL`（只读预览语句）、`v34PreviewPanel`（详情内两行两列按钮 + 语句块）、`v34InsertPreview` / `v34CopyPreview`。
2. `cmd/opstool/paint_inspector_windows.go`：对象详情改为「名称/浏览来源/限定名/库/schema + 列概览 + 只读预览」；无列时给能力不可用回退。
3. 测试 4 个文件覆盖 D3851–D3860、D3861–D3865、D3866–D3870、D3876–D3885、D3891–D3895。

## 阻塞点（需 Codex）
- **真实派发**（D3871–D3875，10 项中的 5 项）：`interaction_windows.go` 属共享入口，需加一行
  `default: if d.dispatchV34SQL(a) { return }`；实现建议见 `reports/deepseek/v34/D34-01/INTEGRATION.md`。
- **外部 UIA**（D3886–D3890）：待 D34-05 候选产出后用外部接收器取真实控件名。
- **Core C34-01**：列元数据当前取既有目录快照/演示列；契约审定后只换 `v34ObjectMetaFor` 的数据来源。

## 下一包建议顺序（D34-02）
1. 先读 `tasks/long-run-v34/D34-02.md`（10 组：时间线显示/目标归属/错误内容/恢复路径/一致性/紧凑信息/焦点恢复/中文输入/性能可达/包交接）。
2. 时间线与错误内容可用现有 `runEvent`/`status` 与 `mock` 驱动（INJECT）；D3938–D3940（LOCAL/TARGET）与 D3945（读屏）记 PARTIAL。
3. 恢复路径里的“再次执行”可直接调 `runCurrent`（已有真实入口）；点击路径若需新动作同样受 dispatch 限制 → PARTIAL + 补丁说明。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v34" -Package D34-02 -RequireCheckpoint
go test ./cmd/opstool -run 'TestV34' -json -count=1
```

## 避坑（本轮踩过的）
- 每组证据必须是**独立 JSON 日志**且不含注释行；组间 commit 必须**严格递增**（重开或补提交后要重新推进后续组，逐组 repoint）。
- 组内五行 `(Evidence,Test)` 不得重复 → 一步一个 Test 名。
- 台账行必须按轮次递增；观察列不能含英文逗号。
- `newAppState()` 预置多会话：用 `d.app.active = len(d.app.sessions)-1`，不要写死索引。
- PowerShell 里含中文的长 here-string 易触发解析错误：改用 `"a" + $b` 拼接写文件。
- 预览面板宽度有限：按钮固定“两行两列”，不要在 320 宽详情里排一行。
