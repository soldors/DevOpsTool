# C31-02 FINAL · SQL 分词、选区与实际方言

## 结论

- 轮次 C3151–C3200，50/50 PASS，0 PARTIAL，0 BLOCKED。
- 交付：UTF-8 字节选区/定位语料、PG15.3/PG16.3 真方言矩阵、未闭合词法诊断、性能/分配/有界随机属性、amd64/x86 同摘要。
- 未改 UI、公共契约、依赖或构建配置。

## 实际变更

- `internal/core/sqltext/sqltext.go:26-48` 新增 `DiagnosticKind`、`Diagnostic`、`Diagnose`。
- `sqltext.go:145` 的扫描器可选收集未闭合字符串、标识符、dollar、块注释；`SplitAll/Locate` 返回语句的行为保持不变。
- `internal/core/sqltext/v31_sqltext_test.go:13` 新增 `TestV31C31SQL`，覆盖 C3153–C3200 的纯扫描、属性、性能与回归轮次。
- `internal/adapters/postgres/v31_sqltext_live_test.go:17` 新增 `TestV31C31Dialect`，复用 C31-01 隔离 PG15.3/PG16.3 夹具。

## 关键结果

- 正向选区保留原始字节；反向选区不交换，较高端点作为光标。
- CRLF/LF、补充平面、组合字符、全字节偏移均保持有效 UTF-8 区间。
- 中文 dollar、标识符紧邻美元符、相似结束标签、位置参数均与真实 PG 行为一致。
- DO 写操作、COPY FROM STDIN 在最小角色下被拒绝；psql `\dt` 不被客户端解释。
- 末尾 NBSP 由客户端原样保留，PG15/PG16 驱动拒绝，未静默裁剪。
- 70,000 字节/2000 条重复标签脚本扫描 577µs；4117 字节密集转义 `AllocsPerRun=1.0`。
- 1,048,577 字节未闭合字符串扫描+诊断 1.0555ms，低于 5s 本机上界。
- amd64/x86 测试二进制对同一语料输出完全相同的区间摘要。

## 验证

- C3197：sqltext 全包 83 个命名测试/子测试通过，vet 无输出。
- C3198：live 标签 sqltext/postgres 测试二进制编译成功；未设 `OPSTOOL_PG_LIVE=1` 时运行明确 SKIP。
- C3199：Windows amd64/386 全程序构建成功。
- amd64 SHA256：`edb6db5b50d042f1280409796158274b8440d41b9009b2dad923dcef0bfb2a70`。
- x86 SHA256：`d28e07468326080cc614f17cb17646a3f665c82a1ff8104ee1a34564b1beaf7a`。

## 支持边界

- `Diagnose` 不是完整 SQL 语法验证器。
- psql 元命令、U& 转义字符串、COPY 协议交互、DO/存储过程内部语义未扩大支持。
- Unicode 空白不按 ASCII 空白静默裁剪。
- 详细矩阵与入口见 `checks/C3200-handoff.md`。

## DevTools 参考

- R01：`schema_refresh.go` 的 `startNodeRefresh`/`resumeSchemaReexpand` 与 `schema_paging.go` 的 `trimSchemaPage`；本包借局部刷新边界，未改 UI。
- R03：`datagrid_filter.go` 的 `VisibleDataIndices`；借“原字节与显示片段分离”的思路。
- R05：`query_timeout.go` 的 `beginTabRun`/`releaseTimedOutRun`；借任务归属，Core 只提供最小选区契约给 DeepSeek。

## 交接

- DeepSeek 按 `checks/C3193-deepseek.md` 传入 Scintilla 字节选区，不自行按 rune 重算偏移。
- Codex 可在 UI 调用 `Diagnose` 显示未闭合提示；是否阻止执行由产品策略决定，Core 未改变既有切片行为。
- 候选留在 `.cache/v31-core-build/C31-02/`，未进入 Git 工作树。
