# DeepSeek v34 · RESUME

## 状态
- 分支 `v34-deepseek`，基线 `dd161c05`。
- **D34-01 完成**：50/50，40 PASS / 10 PARTIAL，end `b0f905ac`。
- **D34-02 完成**：50/50，46 PASS / 4 PARTIAL，end `b9f29bcb`（= `v34-D34-03-start`）。
- **累计 100 / 250 轮**；D34-03 / D34-04 / D34-05 未开始，下一轮 **D3951**。
- 工作树干净。

## D34-02 交付摘要
- 新增 `ui_v34_sql_timeline_windows.go`：五段阶段（排队/连接/执行/返回/终态）、冻结目标（名称+短 RunID+只读/生产）、
  五类失败摘要与脱敏（host:port→***、password***、60 字压缩）、状态条与三个恢复入口（`run` / `restab` 2 / `inspector`，复用既有动作，点击真实可用）。
- `paint_sql_windows.go`：状态条内嵌结果区顶部（内部下移 `r.Top`，不改全局布局）。
- 测试：`ui_v34_sql_timeline2/3/4_windows_test.go`（27 个独立用例覆盖 D3901–D3944）+ `ui_v34_sql_sleep_windows_test.go`（等待夹具）。

## 下一包（D34-03，D3951–D4000）
1. 先读 `tasks/long-run-v34/D34-03.md` 十组：结果概要 / 列详情 / 源行交互 / 导出确认范围 / 导出前提示 / 前台闭环（LOCAL×5）/ 状态与进度 / 历史与快照 / 视觉与资源 / 包交接。
2. 可注入推进的组（建议先做）：D3951–D3975（概要/列详情/源行/导出参数/导出前提示）、D3981–D3985（导出状态）、D3986–D3990（历史回焦）、D3991–D3995（10k/深色/紧凑/多窗口/高 DPI 裁切）。
3. D3976–D3980 为 LOCAL（原生另存为路径/覆盖/Esc/Enter）→ PARTIAL + 步骤（与 v33 D3721–D3725 同口径）。
4. 复用现有：`cellOriginal`/`rowOriginal`/`visibleRowOrder`/`exportDialogTarget`/`waitExport`/`d.exportUI`（见 v33 D33-03 测试可直接搬）。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v34" -Package D34-03 -RequireCheckpoint
go test ./cmd/opstool -run 'TestV34' -json -count=1
```

## 台账/机检坑（本轮新增）
- 五个一轮的组必须**同一证据 commit**：若某轮是 PARTIAL 文档、其余是 JSON 日志，要把它们放进**同一个提交**再 repoint 五行。
- 组内五行 `(Evidence,Test)` 不得重复 → 每轮独立 Test 名（本轮把 3 个合并用例拆成 15 个）。
- 证据 commit 必须严格递增：任何时候重写日志，都要 bump 该组并 repoint。
- 轮号解析用 `[int]$r.Substring(1)`，不要用 `Substring(4)`。
- 不要在 `layout.targetBar` 放常驻 UI；不要在状态条里再注册 `run`（v31 用例按 kind 找唯一 run）。
- 状态断言前先清 `s.result`，否则 `v34Stages` 会按 result.status 判成已终态。
