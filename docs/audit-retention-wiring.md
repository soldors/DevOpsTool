# 审计归档、稳定检索与证据导出接线说明（G95–G104）

面向桌面 UI 接线（DeepSeek 维护 cmd/opstool）。实现位于 `internal/core/audit`，全部入口带定向测试；复跑命令见文末。

## 1. 归档与保留策略（M1）

- 存储 = 活动文件 `history.jsonl` + 有上限的多代归档 `.1`（最新）… `.N`（最老）。主线默认：10MB 轮转、保留 3 代归档（`Options{MaxBytes: 10<<20, MaxArchives: 3}`）。
- 可配置策略：`audit.OpenWithOptions(path, audit.Options{MaxBytes, MaxArchives})`。超出上限的最老归档在轮转时被覆盖删除（保留范围外 = 删除）。
- 轮转按"最老代先移位"执行：任何一步失败（归档被锁、替换失败）都中止轮转，当前文件保持完整、记录零丢失，下一次追加自动重试。
- **可恢复轮转（G101/G102/G103）**：轮转是预写日志（WAL）保护的多步文件事务——计划先落盘（`history.jsonl.rotate`），每步执行成功后推进进度；提交点（`.pending → .1`）之前中断 → 冷重开精确回滚（记录零丢失，逐代 SHA256 还原）；提交点之后中断 → 只完成原定保留策略（补删 `.retiring`），不重跑轮转。**回滚阶段同样持久化**（G103）：日志中的回滚进度记录"已确认处理"的撤销步骤，冷重开按指针续作——每一步都能区分"尚未执行 / 已执行但进度未落盘（至多一步，按文件实况校正）/ 已确认完成"，撤销改名成功但进度落盘前中断也能正确续作，不再重扫已确认步骤。
- **恢复未完成的用户可见状态（G103/G104）**：恢复材料仍在时（恢复失败或恢复中），`TakeSnapshot` 不发布快照（返回带代次哨兵的空范围，恢复完成后也不会静默变成有效快照），`QuerySnapshot/GetSnapshot/ExportAudit` 与**旧读接口 `ReadAll/Query/Get`（G104）** 一律返回 `ErrState`"轮转恢复未完成（存在恢复材料），当前审计布局不完整，暂不能提供快照；请排除占用后重试"——调用方只能得到一致的完整旧视图或明确状态错误，绝不会拿到部分成功结果或把查无记录当成功。恢复失败（如撤销被真实共享锁阻止）→ `Open`/追加/`RecordOnce` 返回 `ErrStorage` 分类错误并保留全部材料；旧版（无日志）现场仅按可唯一解释的布局恢复，**且只有现存证据足以证明轮转已提交（活动文件缺失且归档链 `.1..N` 完整）才执行保留清理**（G104：单凭 `.pending` 缺失不判定已提交），证据不足 → 保留现场并明确报错。
- `ReadAll/Query/Get` 覆盖保留范围内活动文件与全部归档，按历史顺序返回；损坏行/未知版本行逐代跳过并计数，不影响其他记录。
- RecordOnce 的 `Module+RefID` 幂等去重覆盖保留范围内全部代——轮转与进程重启后仍有效。**保留范围外**的记录已被删除，重放会作为新记录写入。
- **RecordOnce 恢复前置（G104）**：幂等判断顺序为"同一把 Store 锁内完成恢复 → 键缓存失效并从完整布局重建 → 检查重复 → 必要时写入"——恢复失败返回分类错误，不根据部分历史作幂等判断（`Recorded` 同口径：恢复未完成先恢复，失败返回 false）。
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
- **快照失效（G100/G101/G102）**：归档被保留清理移出、被移位，或**事务代次变更（同尺寸轮转也检测）** → `QuerySnapshot/GetSnapshot/ExportAudit` 返回 `ErrState`"审计快照已失效…请刷新"。UI 应提示用户重新获取快照。代次校验在**入口与每个成功出口各一次**（正序/仅计数/倒序两遍之间、详情提前命中、导出发布前），且经与轮转同一互斥锁同步读取——轮转全程持锁，调用只会返回完整的原快照，或返回可识别的失效错误，绝不会把轮转中间文件布局当作有效数据。
- **快照字节边界（G101）**：快照扫描用 `io.LimitReader` 强制冻结字节数——活动文件快照后追加的记录不会进入本次范围；恰好跨越边界的不完整行按损坏行截断跳过，不会越界读取。
- **读取故障分类（G102）**：快照扫描区分正常 EOF 与真实读取故障；后者经 `QuerySnapshot/GetSnapshot/ExportAudit` 映射为 `ErrStorage` 分类错误（导出失败保留旧目标并清理临时产物）。
- **追加/轮转期间已开始的分页**：同一快照的重复查询结果一致（不漏行、不重复行、列表有则详情有）。
- **取消**：`ctx` 取消/超时在逐代扫描边界生效，返回 `ErrCanceled`。
- **有界资源**：分页仅物化当页记录（不物化全量）；NewestFirst 查询采用两遍扫描（第一遍计数、第二遍物化窗口）。10 万条实测：全量物化 +51MB vs 有界物化首屏 +3MB、对账 +0.6MB；导出测量见 `TestAuditG102ExportBenchmark100K`（-v 输出即记录）。
- **无持久索引**：JSONL 直接流式扫描在 10 万条规模下 <1s；如需索引可从审计文件安全重建，损坏时回退为全量扫描。

## 3. 证据导出（M3）

```
result, err := store.ExportAudit(ctx, snap, filter, audit.ExportOptions{
    Format: audit.ExportJSONL, Dest: "evidence.jsonl", Overwrite: false,
})
// result: {Dest, Format, Rows, SHA256, SourceFiles, Total}
```

- **同源（G100/G101/G102/G103）**：与查询使用同一 Filter、同一快照冻结范围、同一稳定顺序（含 `NewestFirst`）、**同一行判定**（G103：正序扫描与分块倒读共用换行规整——按 `\n` 切分、整行统一去行尾 `\r`、内容超 `maxRecordLineBytes` 即超限跳过；快照边界截断的半行按损坏行跳过，合法的无换行末行照常解析）。正序一遍流式写出（有界内存）；NewestFirst 按冻结范围从尾部分块倒读、块内行序反转写出，峰值内存 O(块大小 + 单行上限)，不随记录数增长——10 万条实测峰值堆 <6MB。结果与 `QuerySnapshot` 的筛选与排序逐条一致。
- **导出前校验（G101）**：入口校验快照代次与目标冲突；写出前（发布/改名前）再次校验代次——导出期间发生轮转 → 中止并保留旧目标文件，不产出跨代混合证据。
- **白名单字段**：`v/id/module/action/refId/corrId/target/state/errorKind/message/startedAt/finishedAt/durationNanos/environment/counts`。原始 SQL（`sqlPreview`）、资产 ID、会话 ID 等未列入白名单的字段一律不进入证据文件。
- **CSV 公式防护**：沿用项目 `export.FormulaGuard` 契约（=、+、-、@、Tab/CR/LF 开头前置单引号），含逗号/引号/换行的字段双引号包裹 + 内部引号转义。
- **同目标冲突（G100）**：`Dest` 已存在且未声明覆盖 → `ErrState`，旧文件保留。`Overwrite: false` 用原子拒绝覆盖（`commitNewFile`，目标被抢先创建时返回冲突）；`Overwrite: true` 用 `os.Rename` 覆盖。
- **失败路径**：写入/替换失败 → 保留旧文件、清理临时产物、审计历史未改动。
- **SHA256**：导出结果自带文件摘要（流式计算，峰值内存 O(缓冲)），UI 可独立读回比对。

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
