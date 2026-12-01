# SQL 结构快照与比对收口 · 交接工作树状态

- 工作树：`D:/Codes/DevOpsTool/.cache/deepseek-schema-compare-closeout/worktree`
- 分支：`codex/deepseek-schema-compare-closeout`
- 起点：`04e487d48180e1d226cbb4678d44e8a191a157a5`（Core 交接提交）
- 本线提交：
  - `34478361` 快照发布前校验 + 原子拒绝覆盖
  - `9116b691` 发布前最后一次取消复查（临时文件读回后取消）
  - `bed77ed9` 本报告与证据
- 本地 main：`704bae85cd72130faef63cc27c0397dbbb76351b`（未移动）

## 1. 快照落盘修复（已完成）

问题：`Save(Overwrite:true, Limits{MaxDepth:1})` 在发布之后才做独立读回，深度校验在
`loadFile` 里才触发，于是旧目标已被原子替换、函数随后返回 `ErrOverLimit`。

修复（`internal/core/schemacmp/store.go`、`internal/core/atomicfile`）：

- 发布前依次完成：结构上限、字节上限、JSON 嵌套深度、摘要复算，以及**临时文件独立读回**
  （版本/结构/深度/摘要/字节）。任一失败即删除临时文件并返回，旧目标字节保持不变。
- 读完临时文件后、发布前再复查一次 `ctx`：读回期间发生的取消同样保留旧目标并清理临时文件。
- `Overwrite:false` 改用原子「不覆盖」重命名（`atomicfile.Publish`）：Windows 用
  `FileRenameInfoEx` 去掉 `REPLACE_IF_EXISTS`（老内核回退 `MoveFileExW` 不带 REPLACE），
  POSIX 用硬链接；目标在检查后被其他写者抢先创建时返回 `ErrExists` 并保留对方字节。
- `SaveInfo.Bytes` 取自实际写出的字节，`ReadBackBytes` 取自读回，二者相等。
- 新增回归：深度/字节/关系/列/子对象超限、外部临时目录、目标被读者独占导致发布失败、
  并发写者抢跑（`SaveOptions.beforePublish` 测试注入）。
- 文档：`docs/sql-schema-snapshot-core-contract.md` 更新写入流程与 `ErrExists` 语义。

## 2. 联审选择器

原始 overlay 保留在 `D:/Codes/DevOpsTool/.cache/core-sql-schema-compare/review-04e487d4-cd25993c/`；
证据目录内副本（`Replace` 已指向本交接工作树）：

```text
reports/schema-compare-closeout/evidence/review-04e487d4-cd25993c/
├─ overlay-original.json    # Core 原 overlay（原件未改）
├─ overlay.json             # key = 本工作树 independent_review_test.go；value = review_test.go.txt
├─ review_test.go.txt       # 原始 review_test.go（用 .txt 避免被 go vet ./... 当包扫描）
├─ review-prefix.log        # 修复前：4/4 失败
├─ review-after-save.log    # 落盘修复后：save 子用例通过，其余 3 项等待 Core 提交
└─ review-core-worktree-probe.log  # 只读探测：Core 工作树三项比较例已过，仅 save 例失败

reports/schema-compare-closeout/evidence/ 其余文件为门禁与集成日志：
internal-prefix/internal-final、pg15-prefix/pg15-final、mssql-prefix/mssql-final、
vet-*、build-*、smoke-*、overlay-integration.json。
```

复跑命令（在本工作树根执行）：

```powershell
go test -overlay "reports/schema-compare-closeout/evidence/review-04e487d4-cd25993c/overlay.json" `
  ./internal/core/schemacmp -run '^TestSchemaCompareIndependentReview$' -v -count=1 -timeout 60s
```

## 3. 当前门禁（代码 HEAD `9116b691`；其后的文档提交不影响源代码与产物）

| 项 | 结果 |
| --- | --- |
| `internal/core/schemacmp`、`internal/core/atomicfile` | PASS |
| `go test ./internal/... -count=1` | 全部 ok |
| 普通 / live-tagged `go vet ./...` | 0 |
| PG15 独立实例（`OPSTOOL_PG_LIVE=1`，9 项） | 全 PASS |
| SQL Server LocalDB（`OPSTOOL_MSSQL_LIVE=1`，11 项） | 全 PASS |
| amd64/386 构建 + 双产物 `-smoke -render gdi` | exit 0 |

## 4. 集成预演（本线提交 × 当前本地 main）

独立集成工作树：`D:/Codes/DevOpsTool/.cache/deepseek-schema-compare-closeout/integration`
（detached，从本地 `main` = `704bae85` 新建，未移动 main）：

- 首次合入（`34478361`）无冲突，merge 提交 `3e31ff3a`；`./internal/...` 全量全部 ok。
- 合入加固后的分支（`2d96dbeb`）无冲突，merge 提交 `154f6219`。
- 最终合并后：`internal/core/schemacmp`、`internal/core/atomicfile` PASS；普通 `go vet ./...` 0；
  amd64/386 构建成功；双产物 `-smoke -render gdi` exit 0。
- 联审选择器：`failed-save-preserves-destination` PASS，其余 3 项仍等待 Core 提交。
- 最终集成产物 SHA256：x64 `50B3882D03F5A100CB049EC8DD1579F01DDFC938E9436BC6CD847A9781F0A591`，
  x86 `88ECE0A8A215F0483DB9148B5324343BBB66318DD04BA98D7ECB4C8DBF6C229F`。

本线分支产物 SHA256：x64 `1D554A7C4F26BFC936EE2FD28D0CC4631B0780EFDC96181825FACF0A3FA4798B`，
x86 `35CF7D73187E755A9CBCBD4B539F6EAFEAB7A762294A8037B9856B5C02F74DF7`。

## 5. 等待 Core 的提交（本次未完成联合验收）

Core 工作树 `D:/Codes/DevOpsTool/.cache/core-sql-schema-compare/worktree` 在轮询截止
（2026-12-01 14:17 CST）仍停在 `04e487d4`，以下修复尚未提交（该工作树未被本线改动）：

```text
M internal/adapters/mssql/schemacmp.go
M internal/adapters/postgres/schemacmp.go
M internal/core/schemacmp/capture.go
M internal/core/schemacmp/compare_diff.go
M internal/core/schemacmp/compare_test.go
M internal/core/schemacmp/types.go
?? internal/core/schemacmp/independent_review_test.go
```

只读探测（不改 Core 工作树，日志 `evidence/review-core-worktree-probe.log`）：三项比较用例
（column-insert-before-match、tables-only、expression-whitespace）在 Core 工作树已通过，仅
`failed-save-preserves-destination` 仍失败——该失败正是本线已修复的落盘问题。因此 Core 提交后
合并预期直接得到 4/4。

**等待的 SHA：`04e487d48180e1d226cbb4678d44e8a191a157a5`**（Core 分支当前 tip，无干净提交）。

拿到提交后的步骤：

1. 本线 `git merge codex/core-sql-schema-compare`（预期无冲突；本线只改 `store.go`、
   `atomicfile`、`store_test.go`、契约文档与 `reports/`）。
2. 重跑联审选择器，确认 4/4。
3. 重跑 `schemacmp`/`atomicfile`、`./internal/...`、普通与 live-tagged vet、
   PG15/LocalDB 隔离真库、amd64/386 构建与 GDI smoke。
4. 在独立集成工作树（从本地 `main` = `704bae85` 新建）合入本分支并复验；不移动 main、不推送。
