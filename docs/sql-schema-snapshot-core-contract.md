# SQL 结构快照与离线比对 Core 接线契约

本文件对应 `codex/core-sql-schema-compare` 的 Core 入口，供 UI 线（DeepSeek）接线使用。
Core 只提供**只读目录采集 + 快照落盘 + 离线结构比对**，不修改 `cmd/opstool`、`internal/editor` 与任何界面文件，
也不提供任何迁移 SQL 生成或执行入口。

红线（评审时逐条核对）：

- 只读取数据库目录视图（`pg_catalog.*` / `sys.*`），不读取业务数据行。
- 快照只保存元数据、范围与必要来源标识；凭据、连接串、主机、业务数据一律不落盘。
- 比对结果是结构化差异（`Diff`），不含 DDL 文本、不含可执行语句。
- 跨引擎比较显式拒绝：首版只支持 PostgreSQL↔PostgreSQL、SQL Server↔SQL Server。

## 1. 生产入口

| 能力 | 入口 | 位置 |
| --- | --- | --- |
| 采集结构快照（PG） | `(*postgres.Adapter).CaptureSchemaSnapshot(ctx, req)` | `internal/adapters/postgres/schemacmp.go:130` |
| 采集结构快照（MSSQL） | `(*mssql.Adapter).CaptureSchemaSnapshot(ctx, req)` | `internal/adapters/mssql/schemacmp.go:140` |
| 通用采集（自定义 provider） | `schemacmp.Capture(ctx, provider, req)` | `internal/core/schemacmp/capture.go:287` |
| 落盘 / 读回 / 只看头部 | `schemacmp.Save` / `schemacmp.Load` / `schemacmp.Inspect` | `internal/core/schemacmp/store.go:140` / `:253` / `:349` |
| 离线比对 | `schemacmp.Compare(left, right)` | `internal/core/schemacmp/compare.go:171` |
| 结构摘要复算 | `schemacmp.CanonicalStructureBytes` / `DigestOfBytes` | `internal/core/schemacmp/digest.go:55` / `:63` |

按驱动选适配器与既有 SQL 入口一致（见 `cmd/opstool/export_stream_windows.go:64` 的 `postgres.New()` / `mssql.New()` 分支）。

## 2. 采集：最小调用

```go
req := schemacmp.CaptureRequest{
    Target:  target,                       // 冻结的 core.Target（含 Database/ReadOnly/TLSMode）
    Secrets: secrets,                      // 只用于连接，绝不写入快照
    Schema:  "public",                     // 用户显式选择的 schema
    IncludeViews: true,
    Budget:  schemacmp.Budget{MaxSeconds: 60, MaxObjects: 500, MaxBytes: 8 << 20},
}
snap, err := postgres.New().CaptureSchemaSnapshot(ctx, req)
if err != nil {
    // 用 core.IsKind(err, core.ErrPermission/ErrNotFound/ErrAuth/ErrCanceled/ErrTimeout/ErrInvalid/ErrState) 分支
}
```

- `req.Target.Database` 是唯一真相：provider 用连接实际返回的 `current_database()` / `DB_NAME()` 核对，
  不一致直接 `ErrState` 失败，不做“跨库拼接”。
- 未显式指定的预算字段取默认值：对象 4000、字节 24 MiB、时间 90 s（上限 30 min），见 `internal/core/schemacmp/capture.go:19`。
  `MaxSeconds` 为负值表示只沿用调用方 `ctx`。
- 系统 schema（`pg_catalog`、`information_schema`、`sys`、`INFORMATION_SCHEMA`）默认拒绝，需 `IncludeSystemSchemas` 显式开启。
- 一次采集 = 一次连接 + 一个事务；目录往返次数记在 `snap.Stats.CatalogQueries`（两个驱动均为 5）。

采集覆盖的对象面：表/视图（含分区表、物化视图）、列顺序与类型参数、NULL、默认值、标识/生成列、排序规则、注释、
主键、唯一键、外键（含引用目标与删除/更新动作）、检查约束、索引（方法、唯一、键列顺序、DESC、NULLS、INCLUDE、过滤谓词、表达式键）。

## 3. 一致性策略（并发 DDL）

| 驱动 | 策略 | 快照声明 |
| --- | --- | --- |
| PostgreSQL | 单连接 + `READ ONLY` + `REPEATABLE READ` 事务 | `Source.Consistency` 含 `repeatable-read`，`Coverage[consistency]=complete` |
| SQL Server（库允许快照隔离） | `BeginTx(LevelSnapshot)` | `Source.Consistency = "snapshot-transaction"`，`Coverage[consistency]=complete` |
| SQL Server（库未开启快照隔离） | 退化为 `REPEATABLE READ` | `Source.Consistency = "repeatable-read-transaction"`，`Coverage[consistency]=partial`，此时 `snap.Complete()==false` |

含义：并发 DDL 不会被拼进同一份快照；若采集被取消或中断，整份快照作废而不产出“看似完整”的结果。

SQL Server 的快照能力判定读 `sys.databases.snapshot_isolation_state = 1`（`internal/adapters/mssql/schemacmp.go:40`）。
本地实例上 `DATABASEPROPERTYEX(DB_NAME(),'AllowSnapshotIsolation')` 恒为 `NULL`（仅 Azure SQL 支持），不能作为依据。

## 4. 范围如实声明（权限 / 预算 / 中断）

`snap.Complete()`（`internal/core/schemacmp/types.go:518`）是**能否把缺席当作删除**的唯一依据，它要求
`Scope.Relations` 与 `Coverage` 中 `relations-enumeration` / `consistency` / `budget` 全部为 `complete`。

| 场景 | 表现 | UI 建议 |
| --- | --- | --- |
| 权限受限（PG 无 USAGE/SELECT、MSSQL 无 CONTROL 或仅列级授权） | `Scope.Relations = limited`，`Coverage[catalog-access]=limited`，原因文案含“未观测不等于不存在” | 显示“清单受权限所限”，禁止提供“删除”类结论 |
| 预算截断（对象数/字节数） | `Scope.Relations = partial`，`Coverage[budget]=partial`，`Collector.StoppedBy()` 为 `objects`/`bytes` | 提示“已截断，可放大预算重采” |
| 采集中断/取消 | 返回错误（`ErrCanceled`/`ErrTimeout`），无快照 | 走取消分支，允许重试 |
| 对象可见但无 SELECT 权限 | 该关系 `Readable=false`，列/索引/约束 `Coverage=unavailable`，`RelationIssues()` 非空 | 只展示对象名，不展示结构 |
| schema 不可见 / 不存在 | PG 区分 `ErrPermission`（无 USAGE）与 `ErrNotFound`（不存在）；MSSQL 架构名不存在时返回 `ErrNotFound`（“没有可见的架构”，`internal/adapters/mssql/schemacmp.go:166`），架构存在但零可见且登录无数据库 CONTROL 时返回 `ErrPermission`（`:206`）——真库实测 `sys.schemas` 不按权限过滤，故“看得到架构行”不等于“看得到对象” | 文案区分“看不到”与“确认不存在” |

## 5. 落盘与读回

```go
info, err := schemacmp.Save(ctx, path, snap, schemacmp.SaveOptions{Pretty: false})   // 覆盖需 Overwrite:true
loaded, err := schemacmp.Load(path, schemacmp.Limits{})                              // 零值取默认上限
head, err := schemacmp.Inspect(path)                                                 // 只读文件头，不解析全部关系
```

- 写入流程：封存并重算摘要 → 结构/深度/字节上限 → 写临时文件 → `Sync` → 关闭 → 复查 `ctx`
  → **独立读回临时文件**（深度、版本、结构、摘要与字节）→ 复查 `ctx` → 原子发布 → 返回。
  取消、写失败、超限、读回不符或发布失败时旧文件保持不变，临时文件由 `Save` 清理。
  Windows 实测：`FileRenameInfoEx` 只在目标读者的共享模式含 `FILE_SHARE_DELETE` 时放行替换；
  读者不放行时发布失败且**旧字节完整保留**、临时文件同样被清理——见
  `internal/core/atomicfile/atomicfile.go`、`internal/core/atomicfile/atomicfile_windows_test.go`。
- `Overwrite:false` 使用原子「不覆盖」重命名，不是“先 `Lstat` 再覆盖”：目标在检查之后被其他写者
  抢先创建时返回 `ErrExists`，并保留对方字节（见 `atomicfile.Publish`）。
- `SaveInfo`：`Path` / `Bytes` / `ReadBackBytes` / `ContentDigest` / `StructureDigest`；`Bytes != ReadBackBytes` 即为异常。
- 文件不含凭据：`source` 只有驱动、引擎版本、数据库名、catalog 标识、标识符规则、排序规则、一致性模式。
- 版本与损坏分类用 `errors.Is` 判定，不要匹配文案：

| 哨兵 | 触发 | 位置 |
| --- | --- | --- |
| `ErrMissing` | 文件不存在/不可打开 | `internal/core/schemacmp/store.go:37` |
| `ErrUnknownVersion` | `formatVersion` 缺失、为 0 或高于当前版本 | `:29` |
| `ErrCorrupt` | JSON 非法、未知字段、摘要不符、必需字段缺失 | `:31` |
| `ErrOverLimit` | 超出 `Limits`（文件体积/关系/列/子对象/嵌套深度） | `:33` |
| `ErrExists` | 目标已存在且未 `Overwrite` | `:35` |

默认读取上限：64 MiB 文件、20000 关系、2000 列、4000 子对象、深度 24（`Limits` 零值取默认，负值表示不限）。

## 6. 摘要分层（为什么两次采集不会污染差异）

- `ContentDigest`：整份快照的规范化 JSON 摘要，绑定 `capturedAt` 与 `snapshotId`，用于归档与“同一份文件”校验。
- `StructureDigest`：结构投影摘要，**排除**采集时间、快照 ID、引擎版本、体积统计与自由文本原因；
  索引定义不含瞬时 `index_id`，`TypeClass` 不进入投影，表达式键列保留文本。
- 因此“同库两次采集”`StructureDigest` 相同、`ContentDigest` 不同；复算方式：
  `DigestOfBytes(CanonicalStructureBytes(snap)) == snap.StructureDigest`。

## 7. 离线比对

```go
diff, err := schemacmp.Compare(left, right) // 两份快照：实时/文件、文件/文件皆可
```

三种组合都被支持：两次采集、一次采集 + 一份已存快照、两份已存快照。

判定规则（实现见 `internal/core/schemacmp/compare_diff.go`）：

- 对象按**稳定名称归属**（先精确匹配，再按引擎语义允许的大小写折叠匹配），从不使用 OID/index_id 等瞬时标识；
  两个库里恰好相同的 OID 不会被当作同一对象。
- 只有当缺席一侧能证明清单完整（`scopeComparable && other.Complete()`）时才判 `added` / `removed`；
  否则归 `indeterminate`，并在 `RelationDiff.Reasons` 写明原因、`Evidence` 带上对照侧的覆盖声明。
- 折叠匹配未证明时只作为线索：名称变化记 `field=nameCase` 且 `Proven=false`，目标显示 `a → b`。
- 两侧都存在的对象：若它的**全部**差异都不可证明（权限或采集范围所限，典型是 `readable` 不同 + 未证明完整的列缺失），
  关系级 `Kind` 归 `indeterminate`，`Reasons` 说明原因、`Evidence` 带上两侧的覆盖缺口；只要存在一处 `Proven=true` 才保留 `modified`。
  UI 不得把 `indeterminate` 渲染成“结构已修改”。
- 重命名只在签名唯一时成对，且一律 `Proven=false`；同签名多对多退化为新增+删除。
- 只有可证明等价的文本变化才降噪（空白、括号、大小写、`(0)` vs `0`）；其余保留目录原文，
  同时给出 `LeftNorm`/`RightNorm`。截断的表达式/谓词一律 `Proven=false`。
- 输出稳定有序：先按 `Key`（`schema\x00name`）再按 `Kind`；同一对输入永远得到同一字节结果（结果内无时间戳）。

## 8. 结果字段（UI 直接消费）

```
Diff{FormatVersion, Left Side, Right Side, ScopeComparable, ScopeChanges[], Relations[], Summary}
Side{SnapshotID, CapturedAt(RFC3339 UTC), Driver, EngineVersion, Database, Schema, IdentifierRule,
     Scope(CoverageStatus), Complete, Relations, ContentDigest, StructureDigest}
RelationDiff{Key, Name, LeftName, RightName, Kind, Changes[], Reasons[], Evidence[]}
Change{Aspect, Target, Field, Left, Right, LeftNorm, RightNorm, Proven, Note}
DiffSummary{LeftRelations, RightRelations, Added, Removed, Modified, Indeterminate, Unchanged,
            ProvenChanges, UnprovenItems}
```

- `Diff.Total()` = added+removed+modified+indeterminate；`Diff.HasChanges()` 另计范围级差异；
  `Diff.RelationsOf(kind)` 按类型筛选；`Diff.Find(name)` 按匹配键或任一侧名称定位。
- `Aspect` 取值：`scope` / `relation` / `columns` / `primary-key` / `unique-keys` / `foreign-keys` / `checks` / `indexes`
  （常量 `SideScope`…`SideIndexes`，`internal/core/schemacmp/compare.go:27`）。
- `Field` 常见取值：列 `position|type|nullable|default|defaultText|defaultKind|identity|computed|generated|collation|comment|presence|rename`；
  键 `columns|nullsNotDistinct|reference|refColumns|onDelete|onUpdate|match|deferrable|enforced|presence|rename`；
  索引 `method|unique|primary|clustered|valid|columns|predicate|predicateText|definition|presence|rename`；
  关系 `presence|kind|readable|nameCase`。
- **`Proven` 是界面着色/结论的唯一依据**：`Proven=false` 的条目要展示 `Note` 里的“为什么不能断定”，
  不得合并成“已变更”。`Summary.ProvenChanges` / `UnprovenItems` 给出总量。
- `ScopeChanges` 解释两侧范围是否可直接对照（不同 schema、不同库、任一侧不完整都会留下条目）。

## 9. 取消与资源

```go
ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
snap, err := mssql.New().CaptureSchemaSnapshot(ctx, req) // ErrCanceled / ErrTimeout
```

- 取消/超时后连接与会话被释放，后续调用照常可用；真库验收以 `pg_stat_activity` / `sys.dm_exec_sessions` 计数核对
  （`internal/adapters/postgres/schemacmp_live_test.go:568`、`internal/adapters/mssql/schemacmp_live_test.go:696`）。
- 临时文件命名 `.opstool-snapshot-*`，成功与失败路径均清理；验收用例断言目录零残留。
- `Save` 在发布前再次检查 `ctx`，取消时保留旧文件。

## 10. 已知边界

- 首版不做跨引擎比对，也不生成/执行任何 DDL。
- 表达式与谓词以目录原文为准；目录被截断（超长 `CHECK`/过滤谓词）时只作未证明差异。
- SQL Server 的元数据可见性由权限决定：无权限对象不会出现在 `sys.objects`，因此“看不到”只能声明为 `limited`，
  不能推出“不存在”。PG 的列级授权对象记为 `Readable=false` 并声明列结构不可观测。
- 分区表按关系逐个采集；分区键与分区边界不属于本版结构面。
- 索引物理状态（如 MSSQL `disabled`、PG `invalid`）以未证明差异 + 覆盖声明呈现，不影响对象身份。
- `Inspect` 只读文件头部 256 KiB；`Snapshot` 的字段顺序保证 `stats` 在 `relations` 之前，头部即可拿到关系数。
- 覆盖写快照时不要把目标文件长期握在 `os.Open` 句柄里（Go 的 `os.Open` 不含 `FILE_SHARE_DELETE` 共享）：
  此时 `Save(Overwrite:true)` 会返回发布失败、旧文件保持原样、临时文件被清理。预览请用 `Load`/`Inspect`
  读完即关，或按 `ErrExists`/失败分支提示“文件正被占用”，不要静默重试。
- `Overwrite:false` 的 `ErrExists` 可能是并发写者抢跑导致（发布原语原子拒绝），不要把它当成“文件损坏”。

## 11. 复跑命令

```powershell
# 单元与离线门禁（无需数据库）
go test ./internal/... -count=1
go vet ./...

# 真库验收（自建夹具，仅合成元数据；DDL 只在独立实例/唯一命名临时库上执行）
$env:OPSTOOL_PG_LIVE = "1"        # PostgreSQL：initdb 独立实例（默认 PG15，可用 OPSTOOL_V34_PG15 覆盖 bin 目录）
go test -tags live -count=1 -v ./internal/adapters/postgres/ -run TestV35
$env:OPSTOOL_MSSQL_LIVE = "1"     # SQL Server：独占 LocalDB 实例
$env:OPSTOOL_MSSQL_ALLOW_FIXTURE = "1"
go test -tags live -count=1 -v ./internal/adapters/mssql/ -run TestV36
go vet -tags live ./...
```

性能与规模指标由 `TestV35CaptureScaleMetrics` / `TestV36CaptureScaleMetrics` 以 `V35-METRICS` / `V36-METRICS` 前缀输出
（耗时、峰值堆、目录往返、取消后会话数、临时文件残留），用于在同一测量口径下做前后对照。
