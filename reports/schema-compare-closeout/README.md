# SQL Server / PostgreSQL 结构快照与比对 · 交付报告

- 工作树：`D:/Codes/DevOpsTool/.cache/deepseek-schema-compare-closeout/worktree`
- 任务分支：`codex/deepseek-schema-compare-closeout`
- 接手起点：`365be401`；实现提交：`a9610001`
- 本地 main：`704bae85cd72130faef63cc27c0397dbbb76351b`（未移动、未推送）
- Core 原工作树：`04e487d4`（保持原状，未改动）
- 隔离集成工作树：`D:/Codes/DevOpsTool/.cache/deepseek-schema-compare-closeout/integration`

## 1. 交付内容

### 1.1 Core 比较修复（交接包，按 SHA256 固定）

来源：`D:/Codes/DevOpsTool/.cache/deepseek-schema-compare-closeout/core-handoff-2fdada3d/`

- `core-compare.patch` 经 `git apply --check` 后应用；七个来源文件（6 个已跟踪 + 1 个未跟踪联审测试）
  的 SHA256 与 `source-sha256.txt` 全部一致。
- 修复内容：
  1. **列前插**：列按名称配对，插入新列不再造成位置错配或越界。
  2. **仅表范围**：`relation-kinds` 覆盖声明新增 `AspectRelationKinds` 与类型级 `Extra`；
     仅采集表时未纳入的视图只能判 `indeterminate`，不得判 `deleted`。
  3. **引号内空格**：表达式归一化保留引号内空白语义，`'a  b'` 与 `'a b'` 判为真实差异，
     结构摘要也按语义区分。
  4. 关系级「全部差异不可证明」时归 `indeterminate` 的行为随覆盖声明一起收紧。
- 联审测试 `independent_review_test.go.txt` 已作为常规回归落到
  `internal/core/schemacmp/independent_review_test.go`，无需 overlay 即可参与全量测试；
  历史 overlay 仅作为评审原件留档。

### 1.2 DeepSeek 快照落盘修复（保留）

- 发布前完成：结构上限、字节上限、JSON 深度、摘要复算，以及临时文件独立读回；
  读完后再复查一次取消。
- 任何失败（超限、取消、读回不符、发布失败）都保留旧目标字节并清理临时文件。
- `Overwrite:false` 使用原子「不覆盖」发布（Windows `FileRenameInfoEx` 去 REPLACE，
  老内核回退 `MoveFileExW`；POSIX 硬链接），并发写者抢跑返回 `ErrExists` 且保留对方字节。
- 契约文档 `docs/sql-schema-snapshot-core-contract.md` 已同步。

## 2. 四条联审（常规回归，非 overlay）

`go test ./internal/core/schemacmp -run '^TestSchemaCompareIndependentReview$' -v -count=1`

| 子用例 | 分支结果 | 集成结果 |
| --- | --- | --- |
| column-insert-before-match | PASS | PASS |
| tables-only-does-not-prove-view-removal | PASS | PASS |
| expression-literal-whitespace | PASS | PASS |
| failed-save-preserves-destination | PASS | PASS |

修前证据（4/4 失败）在 `evidence/review-04e487d4-cd25993c/review-prefix.log`；
Core 工作树的只读探测 3/4（仅 save 例失败，正是本线修复项）在
`evidence/review-04e487d4-cd25993c/review-core-worktree-probe.log`。

## 3. 门禁

### 3.1 任务分支（`a9610001`）

| 项 | 结果 |
| --- | --- |
| 四条联审 | 4/4 PASS |
| `internal/core/schemacmp` + `internal/core/atomicfile` | PASS |
| `go test ./internal/... -count=1` | 全部 ok |
| `go vet ./...` | 0 |
| `go vet -tags live ./...` | 0 |
| PG15 隔离 initdb 实例（`OPSTOOL_PG_LIVE=1`，9 项） | 9 PASS / 0 FAIL |
| SQL Server LocalDB（`OPSTOOL_MSSQL_LIVE=1`，11 项） | 11 PASS / 0 FAIL |
| amd64/386 构建 | 成功 |
| 双产物 `-smoke -render gdi` | x64/x86 exit 0 |

分支产物 SHA256：

- `OpsTool-Demo-x64.exe` `29D56C331E098F4B35155E633137E90E14485D8BF5AF22CED77699B983952BA1`
- `OpsTool-Demo-x86.exe` `2CAF059E1B30F638AC1B6C5FB1D11DCE6222FE15B5EF444BC332C35F96B3AAB4`

### 3.2 隔离集成（本地 main `704bae85` + 任务分支 `a9610001`）

- 集成 merge：`c95bbc54`；双亲 `704bae85cd72130faef63cc27c0397dbbb76351b`（main）与
  `a96100015da450410c3d4956217776827ee2d41b`（任务分支）。
- 四条联审：4/4 PASS。
- `schemacmp` + `atomicfile`：PASS；`go vet ./...`：0；`go vet -tags live ./...`：0。
- `go test ./internal/... -count=1`：全部 ok。
- PG15（9 项）与 LocalDB（11 项）真库：全 PASS。
- amd64/386 构建成功；双产物 `-smoke -render gdi` exit 0。

集成产物 SHA256：

- `OpsTool-Demo-x64.exe` `B8D47E6D8558C45989A0EBA07C9C24C24AA7B6C4019968E37A57E806460DCBB1`
- `OpsTool-Demo-x86.exe` `7207775852229157B440A854C98AF79FCBC96EAD97D578E8DC041E02F5EB2D4E`

## 4. 回归与红线

- 未发现可复现的新回归；Core 交接包的 `compare_test.go` 新增用例、既有 schemacmp/atomicfile 用例
  与真库用例全部通过。
- 只读红线保持不变：只读目录视图、快照不含凭据/连接串/业务行、比对结果不含 DDL、跨引擎比较拒绝。
- 快照落盘保护保持在发布前：深度/字节/结构/摘要校验、取消保护、原子拒绝覆盖均未弱化。

## 5. 证据

原始日志：`D:/Codes/DevOpsTool/.cache/deepseek-schema-compare-closeout/evidence/`，
精简副本：`reports/schema-compare-closeout/evidence/`（含联审修复前后日志、
`internal-*`、`pg15-*`、`mssql-*`、`vet-*`、`build-*`、`smoke-*`）。

## 6. 未验项

- 真实客户库/生产实例上的双驱动采集未执行；真库验收使用隔离 PG15 与 LocalDB 夹具、仅合成元数据。
- 跨引擎（PostgreSQL ↔ SQL Server）比较按设计拒绝，未实现也不在本版范围。
- Win7 构建与 Win7 实机未在本轮复跑；UI 接线（快照选择/差异界面）不在本 Core 交接范围。
- Core 原工作树仍有 7 个未提交路径；本次交付以固定交接包为准，未改动该工作树。
