# Core v34 · RESUME

## 状态
- 分支 `v34-core`，基线 `v34-core-baseline` = `dd161c05`。
- **C34-01 完成**（end `f1fd0f83`）。
- **C34-02 完成**：`-RequireComplete` = `READY_WITH_GAPS 50/50 PASS=47 PARTIAL=3`，end 见 `v34-C34-02-end`（= `v34-C34-03-start`）。
- **C34-03 进行中 10/50**（PASS 10）：`-RequireCheckpoint` 通过；下一轮 **C3711**。
- C34-04、C34-05 未开始。
- 工作树干净。

## 本轮交付
### C34-02（C3651–C3700）
- 阶段标记/错误归类/时间边界/显式重试/目标绑定此前已完成；本轮补 C3676–C3695：
  - `v34_audit_test.go`：审计最小投影（RunID/State/ErrorKind/Stage/Rows/Target）与脱敏；旧客户端兼容（阶段缺省、空时间、旧错误枚举、无回调、非 live Demo）。
  - `v34_race_test.go`：取消与到达、关闭与回投、快速重试、慢消费者、连续终态、16 路受控任务、快速关停、竞态面。
- 3 项 PARTIAL 如实记录：C3691/C3692（PG15/PG16 真实实例）、C3695（`-race` 需 cgo/gcc，本机无 gcc）。
- 交接文档：`C34-02/checks/C3696-event-table.md`、`C3697-diagnostic-map.md`、`C3698-ui-example.md`、`C3699-repro.md`、`C3700-package.md`。

### C34-03（C3701–C3750，已完成前 10 轮）
- 新增产品代码 `internal/core/result/stats.go`：
  - `BuildOverview(snapshot) Overview`：仅基于已取回快照统计 `LoadedRows/Columns/Truncated/Sampled/ColumnStats(Nulls/Empty/MaxTextLen/Numeric/NumericBad/Dated/JSONValid/Sample)`，不发起任何数据库请求。
  - `(*View).VisibleOverview()`：按当前筛选/排序后的可见行统计。
  - 列身份：`core.Column` 只有 Name/TypeName → 以名称作 key，重名追加 `#列序` 保唯一。
- 测试 `v34_overview_test.go` 覆盖 C3701–C3710（空、正好上限、超上限、旧结果、复用视图、显示行数、预览粒度、筛选行数、未返回总数、快照更新）。

## 下一轮建议（C3711 起）
1. C3711–C3715 列概览：NULL 个数、空串、文本长度、可解析数值、日期类型 → 用 `stats.go` 的 `ColumnStats` 断言（构造混合快照）。
2. C3716–C3720 特殊类型：Decimal/超大整数/时区/无效数值/JSON 字符串 → 断言原值（`Cell.Text`）不被改写，`NumericBad`/`JSONValid` 计数正确。
3. C3721–C3725 筛选与可见行：按当前可见/整份预览/隐藏列/重复列名/排序+筛选混合 → `VisibleOverview` + `Page(...)` 行范围。
4. C3726–C3730 执行隔离：概览只读快照 → 断言无 runner 调用（fixture 计零）。
5. C3731–C3735 异常：截断/短行/越界列/取消统计/并发关闭 → `Problems` 与错误契约。
6. C3736–C3740 性能：1k×8、10k×12、混合类型、超长字段、同视图重复读取 → `go test -bench` + 记录 ns/op、B/op、allocs/op。
7. C3741–C3745 消费示例；C3746–C3750 包收件（FINAL/INTEGRATION/性能表/异常语料）。

## 复跑
```powershell
pwsh -NoProfile -File tasks/long-run-v34/status.ps1 -Agent Core -Package C34-03 -WorktreesRoot D:/Codes/DevOpsTool/.cache/long-run-v34 -RequireCheckpoint
go test ./internal/core/result -run 'TestC37' -json -count=1
```

## 台账/机检坑（本轮验证）
- 轮号正则用 `^C3\d{3},`（C 线到 C3850，四位够用）。
- 组内 `(Evidence,Test)` 不得重复；PARTIAL 行用独立文档。
- 任何补写前面组后必须按序 re-advance 后续组并逐组 repoint。
- 文档里不要出现 `go test` 字样（会被判成需要 JSON 证据）。
- 优先用 `edit` 工具改 Go 文件：PowerShell 单引号里的 `'1'` 会破坏 replace。
- `core.Column` 无 Key、`core.Cell` 无 Null 字段：用 `Name` / `Value == nil`。
