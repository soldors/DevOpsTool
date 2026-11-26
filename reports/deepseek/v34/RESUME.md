# DeepSeek v34 · RESUME

## 状态（本轮）
- 分支 `v34-deepseek`，基线 `dd161c05`。
- **D34-01 完成**：50/50，40 PASS / 10 PARTIAL，end `b0f905ac`。
- **D34-02 进行中 25/50**（PASS 25 / PARTIAL 0）：前五个检查点已过；下一轮 **D3926**。
- 工作树干净；HEAD 见提交历史末条。

## D34-02 已交付（D3901–D3925）
1. 新增 `cmd/opstool/ui_v34_sql_timeline_windows.go`：五段状态推导（排队/连接/执行/返回/终态）、
   冻结目标展示（名称 + 短 RunID + 只读/生产）、失败摘要与脱敏（host:port → ***、password***、60 字截断）、
   状态条绘制与三个恢复入口（再次执行 = `run`、执行历史 = `restab` 2、失败详情 = `inspector`，均复用既有动作）。
2. `cmd/opstool/paint_sql_windows.go`：在结果区顶部内嵌状态条（内部偏移，不改全局布局），
   避免影响既有输入路由与弹层几何（否则 v6/v31 用例回归）。
3. 测试：`ui_v34_sql_timeline2_windows_test.go`（15 个独立用例覆盖 D3901–D3925）+ `ui_v34_sql_sleep_windows_test.go`（等待夹具）。

## 关键教训（很重要）
- 不要在 `layout_windows.go` 里给 `targetBar` 增高来放状态条：会让 `conn-picker`/工具栏位置变化，
  触发 `TestV6SQLInputRoutesKeepBrowseAndExecutionSeparate` 与 `TestV31LongLabelsAcrossModuleSwitch` 回归。
  正确做法：在 `paintResults` 内部把 `r.Top` 下移（本包已采用）。
- 状态条按钮用 `hits.add`（非 `addFocus`），否则新增可聚焦项会打乱既有焦点链索引（v6 用例按索引取控件）。
- 重复的 `run` 动作 kind 会被 v31 用例扫到（它按 kind 找唯一 run），所以状态条不要再注册第二个 `run`。

## 下一轮
- **D3926**（D34-02 第六组：紧凑信息 760/1000/长连接名/深色/模拟200%）。建议：
  - 复用 `v34tlWin` + `v34paintAt`；断言状态条在窄窗不挤占冻结目标、深色下颜色令牌可用、144/192 DPI 命中不越界；
  - 每轮一个独立 Test 名，一张独立 JSON 日志。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v34" -Package D34-02 -RequireCheckpoint
go test ./cmd/opstool -run 'TestV34' -json -count=1
```

## 台账坑（本轮又踩到）
- 行必须按轮次递增；`[int]$r.Substring(1)` 取轮号，别用 Substring(4) 算偏移。
- 一个组内五行 `(Evidence,Test)` 不能重复 → 每轮独立 Test 名。
- 组证据 commit 必须严格递增：新增/修改日志后要重新 bump 该组日志并 repoint 该组五行。
- 观察列不能含英文逗号；`append(x[:n])` 这种写法会被 vet 拒绝。
