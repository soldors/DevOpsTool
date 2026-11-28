# 审计归档、稳定检索与证据导出接线说明（G95–G101）

面向桌面 UI 接线（DeepSeek 维护 cmd/opstool）。实现位于 `internal/core/audit`，全部入口带定向测试；复跑命令见文末。

## 1. 归档与保留策略（M1）

- 存储 = 活动文件 `history.jsonl` + 有上限的多代归档 `.1`（最新）… `.N`（最老）。主线默认：10MB 轮转、保留 3 代归档（`Options{MaxBytes: 10<<20, MaxArchives: 3}`）。
- 可配置策略：`audit.OpenWithOptions(path, audit.Options{MaxBytes, MaxArchives})`。超出上限的最老归档在轮转时被覆盖删除（保留范围外 = 删除）。
- 轮转按"最老代先移位"执行：任何一步失败（归档被锁、替换失败）都中止轮转，当前文件保持完整、记录零丢失，下一次追加自动重试。
- **可恢复轮转（G101）**：轮转采用 prepare → commit → cleanup 三阶段——当前文件先移为 `.pending`、最老归档移为 `.retiring`、归档从高到低移位，`.pending → .1` 为提交点，提交后才删除 `.retiring`。进程在任何阶段崩溃，冷重开（`ensureOpen`）自动恢复：`.pending` 存在 → 回滚全部移位并还原当前文件与归档（记录零丢失）；仅剩 `.retiring` → 提交已完成，只补删 `.retiring`。
- `ReadAll/Query/Get` 覆盖保留范围内活动文件与全部归档，按历史顺序返回；损坏行/未知版本行逐代跳过并计数，不影响其他记录。
- RecordOnce 的 `Module+RefID` 幂等去重覆盖保留范围内全部代——轮转与进程重启后仍有效。**保留范围外**的记录已被删除，重放会作为新记录写入。
- **单写者策略**：`Open` 获取句柄独占锁（`history.jsonl.writer`），同一审计根目录不允许第二个写者。持有者进程死亡后操作系统自动释放锁 → 立即可接管。

## 2. 快照检索（M2）

```
snap := store.TakeSnapshot()                                    // 冻结读取范围
rows, total, err := store.QuerySnapshot(ctx, snap, filter, page) // 分页
detail, found, err := store.GetSnapshot(ctx, snap, id)           // 详情
```

- **快照 = 冻结读取范围**：保留范围内各代的路径与字节数；活动文件按快照时刻尺寸封顶（其后的追加不进入本次范围）。
- **总数字口径**：快照范围内全部匹配记录数（与数据同源，非估算）。
- **稳定排序**：历史顺序（最老代在前、代内按写入序）；同时间戳不重排；`Filter.NewestFirst` 反转（两遍扫描，内存有界）。
- **快照失效（G100/G101）**：归档被保留清理移出、被移位，或**事务代次变更（同尺寸轮转也检测）** → `QuerySnapshot/GetSnapshot/ExportAudit` 返回 `ErrState`"审计快照已失效…请刷新"。UI 应提示用户重新获取快照。代次校验在**入口与扫描完成后各一次**（G101）：扫描期间发生轮转 → 本次结果作废并返回失效，不返回跨代混合数据。
- **快照字节边界（G101）**：快照扫描用 `io.LimitReader` 强制冻结字节数——活动文件快照后追加的记录不会进入本次范围；恰好跨越边界的不完整行按损坏行截断跳过，不会越界读取。
- **追加/轮转期间已开始的分页**：同一快照的重复查询结果一致（不漏行、不重复行、列表有则详情有）。
- **取消**：`ctx` 取消/超时在逐代扫描边界生效，返回 `ErrCanceled`。
- **有界资源**：分页仅物化当页记录（不物化全量）；NewestFirst 采用两遍扫描（第一遍计数、第二遍物化窗口）。10 万条实测：全量物化 +51MB vs 有界物化首屏 +3MB、对账 +0.6MB。
- **无持久索引**：JSONL 直接流式扫描在 10 万条规模下 <1s；如需索引可从审计文件安全重建，损坏时回退为全量扫描。

## 3. 证据导出（M3）

```
result, err := store.ExportAudit(ctx, snap, filter, audit.ExportOptions{
    Format: audit.ExportJSONL, Dest: "evidence.jsonl", Overwrite: false,
})
// result: {Dest, Format, Rows, SHA256, SourceFiles, Total}
```

- **同源（G100/G101）**：与查询使用同一 Filter、同一快照冻结范围、同一稳定顺序（含 `NewestFirst`）。正序一遍流式写出（有界内存）；NewestFirst 一遍收集全部匹配后反转写出（导出无分页，窗口 = 全部匹配），结果与 `QuerySnapshot` 的筛选与排序一致。
- **导出前校验（G101）**：入口校验快照代次与目标冲突；写出前（发布/改名前）再次校验代次——导出期间发生轮转 → 中止并保留旧目标文件，不产出跨代混合证据。
- **白名单字段**：`v/id/module/action/refId/corrId/target/state/errorKind/message/startedAt/finishedAt/durationNanos/environment/counts`。原始 SQL（`sqlPreview`）、资产 ID、会话 ID 等未列入白名单的字段一律不进入证据文件。
- **CSV 公式防护**：沿用项目 `export.FormulaGuard` 契约（=、+、-、@、Tab/CR/LF 开头前置单引号），含逗号/引号/换行的字段双引号包裹 + 内部引号转义。
- **同目标冲突（G100）**：`Dest` 已存在且未声明覆盖 → `ErrState`，旧文件保留。`Overwrite: false` 用原子拒绝覆盖（`commitNewFile`，目标被抢先创建时返回冲突）；`Overwrite: true` 用 `os.Rename` 覆盖。
- **失败路径**：写入/替换失败 → 保留旧文件、清理临时产物、审计历史未改动。
- **SHA256**：导出结果自带文件摘要，UI 可独立读回比对。

## 4. 最小接线说明（DeepSeek）

| 场景 | 入口 | 用户可见状态 |
| --- | --- | --- |
| 启动 | `audit.Open(path)` | 拒绝（"审计目录已有其他写者"）= 已有实例运行 |
| 查看历史 | `store.TakeSnapshot()` + `QuerySnapshot(ctx, snap, filter, page)` | 快照失效 → 提示刷新（"审计快照已失效"）；ctx 取消 → 静默中止 |
| 查看详情 | `GetSnapshot(ctx, snap, id)` | 同快照 → 与列表一致 |
| 导出证据 | `ExportAudit(ctx, snap, filter, opts)` | 进度（Rows 递增）/ 完成（SHA256）/ 失败（旧文件保留）/ 冲突（需覆盖确认）/ 取消 |
| 关闭 | `store.Close()` | 释放写者锁，下次打开正常 |

## 5. 复跑脚本

```
pwsh -NoProfile -File scripts\run-audit-retention-demo.ps1
```
