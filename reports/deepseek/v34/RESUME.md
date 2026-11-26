# DeepSeek v34 · RESUME

## 状态
- 分支 `v34-deepseek`，基线 `dd161c05`。
- **D34-01 完成**：50/50，40 PASS / 10 PARTIAL，end `b0f905ac`。
- **D34-02 完成**：50/50，46 PASS / 4 PARTIAL，end `b9f29bcb`。
- **D34-03 完成**：50/50，45 PASS / 5 PARTIAL，end 见 `v34-D34-03-end`（= `v34-D34-04-start`）。
- **累计 150 / 250 轮**；D34-04 / D34-05 未开始，下一轮 **D4001**。
- 工作树干净。

## D34-03 交付摘要（验证包，无产品改动）
- 结果概要（空/部分/超限/过滤/切标签）、列详情（类型/NULL/重复名/长名/同名异列）、
  源行交互（大整数/Decimal/CJK/NULL 与空串/过滤后旧行）、导出确认范围（全部/筛选/列投影/零行/切标签快照）、
  导出前提示（合法路径/已有目标/目录占用/非活动标签/取消）、状态与进度（开始/进度/取消/失败/成功）、
  历史与快照（同名/失败/前插/原值复制/关闭回焦）、视觉与资源（10k 宽表/深色/紧凑/多窗口/144DPI）。
- 5 项 PARTIAL：D3976–D3980 原生另存为实体操作（LOCAL），已附复跑步骤。
- 测试文件：`ui_v34_sql_summary_windows_test.go`、`ui_v34_sql_export2_windows_test.go`、`ui_v34_sql_export3_windows_test.go`、`ui_v34_sql_hist2_windows_test.go`。

## 下一包（D34-04，D4001–D4050）
1. 读 `tasks/long-run-v34/D34-04.md`（十组：首启帧/DPI 变化/字体图标/键盘/辅助功能/紧凑/深色/多窗口/加载/包交接）。
2. **大量 PARTIAL 预期**：packages.json 标注 D4009 LOCAL、D4010/D4015 TARGET、D4024/D4030 LOCAL、D4041–D4044 TARGET/LOCAL。
3. 可注入推进：首启布局、DPI 模拟（144/192）、字体族与图标边界、键盘 Tab 顺序、紧凑/深色下新 SQL 功能可达（列概览/预览按钮/状态条）。
4. 复用 v33 D33-01 的焦点回访与 v34 已有的 `v34detailWin`/`v34tlAt` 夹具。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v34" -Package D34-04 -RequireCheckpoint
go test ./cmd/opstool -run 'TestV34' -json -count=1
```

## 台账/机检坑（本轮新增，务必记）
- **轮号正则必须 `^D\d{4},`**：`^D39\d{2},` 匹配不到 D4000，会导致末行被静默丢弃（本轮踩了 3 次）。
- 组内五行的证据提交必须同一 SHA；若某轮是文档、其余是 JSON，要放进同一 commit 再 repoint。
- 组间提交必须递增：补写前面的组后，必须按顺序 bump 后续组并逐组 repoint。
- 文档里出现 `go test` 字样会被判为“需要真实 run/pass”，改成“见 FINAL 门禁段”或去掉。
- 台账按轮号排序后再提交；观察列不含英文逗号。
