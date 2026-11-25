# night-v30 Core · 最终报告

Status: PARTIAL
Evidence: LOCAL|checks/final-audit.txt
Evidence: LOCAL|checks/final-machine-checks.log
Evidence: BUILD|C43/checks/c43-full-tests.log
Evidence: BUILD|C43/checks/c43-full-vet.log
Evidence: BUILD|C43/checks/c43-builds.log
Evidence: BUILD|C43/checks/c43-stress.log
Evidence: BUILD|C45/checks/c45-race-zig-external.log
Evidence: LOOPBACK|C30/checks/c30-loopback-amd64.log.b64
Evidence: INJECT|C1/checks/c1-before-amd64.log
Evidence: LOOPBACK|C18/checks/c18-before-amd64.log.b64
Evidence: LOCAL|C44/checks/c44-followup-env.txt

## 结论与范围

- 60 项均已有独立 RESULT、新证据和独立检查点：**59 PASS、1 PARTIAL、0 BLOCKED**。
- 最终机器复查 **60/60 READY**，60 个检查点 SHA 均唯一；READY 表示可收件，不表示 PARTIAL 缺项已消失。
- 整体 `PARTIAL` 仅来自 C44；其余 59 项通过，未发现新的代码或测试缺口。
- 分支：`night-v30-core`；派发起点：`e6ab5bb84fe4cc1f509ec43ea0902fb4ef2e068b`（`night-v30-follow-up-base`）。
- 产品基线：`f210da4acbe800ac356a85655c1d5278d624f053`。
- 最终源码/测试 HEAD：`352badf27fd5287eb34affa2ded3905318b4f66c`（C43 生产修复）。
- 六十项索引 HEAD：`f6c2b80f4a8f0aaccf87d61fd6d7dd6e7276488a`；第二轮交接 HEAD：`c115675dee787eabd4287cb255edeff2672d25ca`。
- C60 保留第二轮时点的历史检查点；C43、C44、C45 的续跑检查点以本表为准。
- 只操作本线工作树、隔离回环、临时文件和合成数据；未改共享桌面、GLM、DeepSeek 或外部服务。

## 六十项对账

| ID | Status | Checkpoint SHA | 项目 |
|---|---|---|---|
| C1 | PASS | `94fae6664a28302de378f41be9f26355f3ae1f56` | 快照形状异常 |
| C2 | PASS | `c4ed8c96538ce830f21376edad621a2c6d61e2a3` | 同时刻多表示 |
| C3 | PASS | `fabd571b7b981b0f211307fa645d4d7131b94909` | 时间与非法值总序 |
| C4 | PASS | `c4314d0f7ce18d454be32ccf70930ebb22336f52` | 精确数值比较 |
| C5 | PASS | `55ce0e3db33f34f8dd51e7a0fc247050c099b1e2` | CSV 提交流程 |
| C6 | PASS | `93d9fbacf0029d0f1143647bbc2182369f9039c1` | CSV 取消截止 |
| C7 | PASS | `9269fde795a425aea9ff5d2a2a0b72d011efa958` | 同目标导出竞争 |
| C8 | PASS | `90d72e489c35c3855bff48cce0a1f554e291a5e7` | 结果快照冻结 |
| C9 | PASS | `8670d410999337abb47326d8e79577fb855d45c5` | PostgreSQL 标识符与 dollar quote |
| C10 | PASS | `c61fe1b6b8c202de1c07d2bf9ee32e66c70ad299` | SQL 字符串与注释 |
| C11 | PASS | `994c4263555930c028b67e2028eedaac831bd2db` | 跨 UTF-8 光标定位 |
| C12 | PASS | `e750afb664c34316c01d88c19e4755972c798429` | PostgreSQL 预览边界 |
| C13 | PASS | `7d98111ae2a08103521c3f9e5cf198e94645cdf7` | 可取消的真库查询 |
| C14 | PASS | `82d8601cd08ee7f29034406c3bdbdec6a564c3a0` | 参数与类型元数据 |
| C15 | PASS | `ee500cae8c825180d249f3b99239bd67c2b6b452` | 第一轮组合验收 |
| C16 | PASS | `d7141f27f8861f5627b97461de706b4f830e399f` | PostgreSQL 元数据名称边界 |
| C17 | PASS | `84ea9c0f789c6d4231a8c28c02e79dbbe9a14f0e` | 目录页边界 |
| C18 | PASS | `bdb04edb2c5fcf9dbb0c81cd8b3a1807efeccf54` | 日期与时间列透传 |
| C19 | PASS | `1be12fb0075580ddfbe14847eaefe8a822466338` | PostgreSQL 类型缺省策略 |
| C20 | PASS | `75a71aa6f8c43246156c7c82758c9b2087cd065a` | 数值排序热点 |
| C21 | PASS | `be42ebcae4d1d0b8cdce1599a41f1fcfd3fec184` | 多键排序与稳定行号 |
| C22 | PASS | `2e51ae4e42a3d8f4aed06e59c08710842115a8bc` | 视图分页重算 |
| C23 | PASS | `d79ffdb5562386e76e1ccc2f5b4718b03d1695b0` | CSV 多次导出状态隔离 |
| C24 | PASS | `da0146ae660d66d9fd8be512e3047987a8296bbd` | CSV 编码互操作 |
| C25 | PASS | `0967acece2d5f04ecdf8b367e3bf27e12586d3ff` | CSV 投影与公式防护 |
| C26 | PASS | `f191aa8703fe51a6c2112d53d30527b4e7f1ce2d` | CSV 路径错误与保旧 |
| C27 | PASS | `ea162cc9a18c7e368ce9ac1f1b363571d381e690` | SQL 声明序列和光标边界 |
| C28 | PASS | `9f03807842614ca00096243a77d9796df4cfac86` | 分词速度与内存 |
| C29 | PASS | `f938b4f85255c18a46e74bdc1cebd539597a0c57` | 双架构的 CSV/比较一致性 |
| C30 | PASS | `b68ba853bdc710b002f21c270ed5318d39fe8be0` | 第二轮 Core 终验 |
| C31 | PASS | `c0dd87271335133b53195d2c182377195d71b97d` | 分类异常可区分 |
| C32 | PASS | `9a690b6b28b4136a52fe21cb945deba9cb8c1417` | 连接超时后的重试 |
| C33 | PASS | `0f4da776bfb2aca2efcffb93371d1c4d280de0be` | 无行结果 |
| C34 | PASS | `815a1048761d7812cee504547a3122aa63d724f3` | 文本筛选 |
| C35 | PASS | `c2b972d3d80171c5d295999db941302162a0163d` | 日期范围边界 |
| C36 | PASS | `44d5bf2446581b04155df76f914ab4db3fcc96ff` | 数字误判语料 |
| C37 | PASS | `335075e4737fca3867bdc72b1b76a99229660383` | 指数极值 |
| C38 | PASS | `2f554c79d09e678af51f3d7a0c9e9c13e1fc298d` | 注释空选区 |
| C39 | PASS | `83ef883b62c91e87a6a72690a97bfe769bfb57fe` | 空标记和位置参数 |
| C40 | PASS | `bf4f1a8dda2b680c7a602e6b28347b29bf1b4b37` | CSV 首行为空字段 |
| C41 | PASS | `dce5eeee3ea0a7170d505518f3cdf08f4e6d914d` | CSV 高并发取消压力 |
| C42 | PASS | `55838f5c05f3d6e2716096c89b9ac1db34ef0af0` | 宽表 CSV 界限 |
| C43 | PASS | `352badf27fd5287eb34affa2ded3905318b4f66c` | 原子替换后的可读性 |
| C44 | PARTIAL | `f590c67de9228a8a7db2cf58897fadd25d1cb138` | 结果类型跨版本 |
| C45 | PASS | `e29bb85b6bcdfc92b05a4f9db4247980a384e0f0` | 第一轮构建补验 |
| C46 | PASS | `7135c019bf82ddb65f88cf9ac87fcd21de6bc09c` | 目录中列的排序 |
| C47 | PASS | `afb3f3be7d630c8c655892efcdbcf63f677ee864` | 特殊名称和 CSV |
| C48 | PASS | `d322f7ef63b59427da0a83d219b630f17f7aae72` | 时间偏移异常用例 |
| C49 | PASS | `15baf2b3bdc5afdf3cbacfebfe2bf9136315bd0d` | 数值负零 |
| C50 | PASS | `c20d63ae9814a74cb6b94432f0a75064a3f7505e` | 终态订阅归属 |
| C51 | PASS | `a8bfa05f3bda3fd873160bdcbaeacd00e544075f` | 进度稀疏边界 |
| C52 | PASS | `44b90fa854fd3bfd250e0e946c12cf170880d0e2` | 同步失败与异步并发 |
| C53 | PASS | `811cff1b9d811c7ea1c988381b46775194332e1a` | 只读权限与取消联合 |
| C54 | PASS | `6467feec44aef24cd70342fa4a618b449d4ac53a` | PG 池关闭后重开 |
| C55 | PASS | `0e17a3fe60ddca48bef5bb6b3d982a4b92f3c1e3` | Fuzz 回归种子 |
| C56 | PASS | `16f91556ecd604a8aa0d35936b70cd28caa784af` | 中英分号与空白 |
| C57 | PASS | `669acba73fe9faa692c4bbe85f99fddb11d3038f` | CSV 注入防护范围 |
| C58 | PASS | `73b7e3bab002e65da1cca84ddb798adf30bff6a6` | 故障恢复的磁盘摘要 |
| C59 | PASS | `6ae234d22de808a20b38293c6ab546dd795c75e6` | 复跑耗时测量 |
| C60 | PASS | `0ea850afb78503ce532617fd967a3dc6cd4cdf2e` | 终版 Core 交接 |

每项详细命令、退出码、环境和原始证据见对应 `C<ID>/RESULT.md`；汇总索引见 `INDEX.md`。

## 累积实际改动

相对派发起点共有 29 个 `internal` 文件变化：5 个生产文件、24 个直属测试文件；所有权正则审计 0 违规。

### 生产修复

1. `internal/adapters/postgres/snapshot.go:58`
   - 值数多于字段定义时返回 `ErrInternal`，不暴露部分快照。
   - 短行/空行按字段数补 NULL；值读取失败和流错误仍返回错误。
   - 修前证据为索引越界 panic：`C1/checks/c1-before-amd64.log`；amd64/386 回归通过。
2. `internal/adapters/postgres/adapter.go:194`
   - 无时区 timestamp/date 格式由毫秒改为可选 9 位小数，保留微秒/纳秒。
   - timestamptz 继续 UTC RFC3339；date 继续无时区午夜文本。
   - 修前 PG16 `.123456` 被截为 `.123`：`C18/checks/c18-before-amd64.log.b64`；修后真库通过。
3. `internal/core/export/export.go:78`、`internal/core/export/replace_windows.go:12`、`internal/core/export/replace_other.go:7`
   - Windows 生产提交改用 `ReplaceFileW`，目标不存在时回退 `os.Rename`；非 Windows 保持 `os.Rename`。
   - 共享读取句柄保持打开时，旧句柄继续读完整旧文件，目标路径立即读完整新文件；失败仍保旧并清理临时文件。
   - 修前 `os.Rename` Access denied 证据：`C43/checks/c43-before-shared-reader.log`；修后 amd64/386 压力、全量测试、vet、构建和取消/提交压力通过。
4. `internal/adapters/postgres/postgres_test.go:192`
   - C30 全量门禁发现旧断言仍要求 `.123`；按 C18 契约更新为 `.123456`。
   - 这是既有测试契约同步，不是额外生产行为变化；修前失败证据保留在 `C30/checks/c30-before-contract-*`。

### 测试与夹具

- PostgreSQL：异常快照形状、错误分类/脱敏、隔离 PG16 预览/取消/超时/重试/prepared、目录分页与 ordinal、enum/array/jsonb/自定义与未知 OID、时间精度、只读联合取消、池关闭重开。
- result：时间/精确数值总序、Unicode/日期/千位指数/负零边界、多键稳定排序、筛选后分页、10000×20 热点与数值 fuzz。
- export：提交流程、取消/截止阶段、同目标竞争、冻结投影、独立 CSV 读回、编码/公式防护、宽表/空行、Windows `ReplaceFileW` 打开读取者、进度/终态/恢复摘要与双架构 digest。
- sqltext：Unicode/dollar/字符串/嵌套注释、全部 UTF-8 光标与选区、声明序列、全角分号、固定 benchmark 与有界 fuzz。
- result/sqltext 生产代码未改；export 生产代码仅含 C43 平台提交改动；未改共享桌面、GLM、DeepSeek 或其他线路文件。

## 最终验证

环境：Windows、Go 1.26.1、amd64/386；常规全量测试与构建使用 `CGO_ENABLED=0`，race 使用 `CGO_ENABLED=1`、Zig 0.13.0 和 Windows SDK 10.0.26100.0。PG 真链路使用隔离 PostgreSQL 16.3、临时目录和合成只读数据；常规全量不含 `live` 标签。

```text
go test ./... -count=1 # 0
go vet ./... # 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o .build-night30/opstool-amd64.exe ./cmd/opstool # 0
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -o .build-night30/opstool-386.exe ./cmd/opstool # 0
go test ./internal/core/export -run '^(TestDay27C5|TestNight30C6)' -count=50 -cpu=1,2,4 # 0
OPSTOOL_PG_LIVE=1 OPSTOOL_N30_C15_EVIDENCE_DIR=<repo>/reports/core/night-v30/C30/checks go test -tags live ./internal/adapters/postgres -run '^TestNight30Live$/^C15$' -count=1 -v # 0
CGO_ENABLED=1 CC=<repo>/.build-night30/zigcc-wrapper.exe go test -race -ldflags='-linkmode=external' ./internal/core/result ./internal/core/export ./internal/core/sqltext ./internal/adapters/postgres -count=1 # 0
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue night-v30 -Agent Core -Task C<ID> # C1–C60 各 0，60/60 READY
```

原始日志：

- 最新全量测试：`C43/checks/c43-full-tests.log`
- 最新 vet：`C43/checks/c43-full-vet.log`
- 最新 amd64/386 构建：`C43/checks/c43-builds.log`
- 最新 CPU 1/2/4 取消/提交压力：`C43/checks/c43-stress.log`
- C43 打开读取者替换：`C43/checks/c43-after-replacefile-amd64.log`、`C43/checks/c43-after-replacefile-386.log`
- 四包完整 race：`C45/checks/c45-race-zig-external.log`；包装器源码与环境见 `C45/checks/c45-race-zig-wrapper.go`、`C45/checks/c45-race-env.txt`
- PG16 快照到 CSV：`C30/checks/c30-loopback-amd64.log.b64`、`C30/checks/c30-summary.txt`
- 最终 60 项机器复查：`checks/final-machine-checks.log`
- 状态/SHA/所有权审计：`checks/final-audit.txt`

补充结果：

- C20：10000×20 纯数值排序约 27.1–27.9ms、3 allocs/op；范围筛选约 2.50–2.66ms、1 alloc/op。性能数字仅为本机样本。
- C28：SQL 有界 fuzz 10s，802,073 次通过。
- C55：SQL fuzz 793,249 次、数值 fuzz 80,651 次通过；分别验证区间/UTF-8/全部光标和反对称/传递性。
- C29：amd64/386 同一 CSV 均为 505 行、6587 字节，SHA256 `13e774e9676936a315c491b835a56ad54f54df36168a9ed4436decad48901136`，首末原行号一致。
- C41/C43/C60：取消与提交阶段压力在 CPU 1/2/4 重复通过；提交动作取得所有权后，取消/截止不撤销成功终态。

## 已关闭的续跑缺项

### C43 · Windows 打开读者时的原子替换

- 状态：PASS，检查点 `352badf27fd5287eb34affa2ded3905318b4f66c`。
- `ReplaceFileW` 在共享读取句柄打开时完成替换；旧句柄读旧文件，新路径读新文件。
- amd64/386 压力、完整 export 包、全量测试/vet/构建和取消/提交压力均通过。

### C45 · Race detector

- 状态：PASS，检查点 `e29bb85b6bcdfc92b05a4f9db4247980a384e0f0`。
- 使用现有 Zig 0.13.0 与 Windows SDK `synchronization.lib` 完成外部链接，四包完整 race 全部通过。
- 原 `CGO_ENABLED=0` 和无 gcc 的失败日志保留为历史证据；未下载或安装新工具链。

## 剩余缺项与复跑条件

### C44 · 第二个 PostgreSQL 大版本

- 状态：PARTIAL，检查点 `f590c67de9228a8a7db2cf58897fadd25d1cb138`。
- 已证：授权本地 PG16.3 的 `int4,numeric,timestamptz,date,text`、NULL、截断和只读权限通过。
- 缺项：没有第二个授权 PostgreSQL 大版本，无法完成跨版本类型/排序对照。
- 2026-11-25 复核：PATH 无 PostgreSQL 服务端；用户缓存仅有 `embedded-postgres-binaries-windows-amd64-16.3.0.txz`（22,797,132 字节）。未下载新版本、未连接外部服务。
- 证据：`C44/checks/c44-pg16-types.log.b64`、`C44/checks/c44-env.txt`、`C44/checks/c44-followup-env.txt`。
- 复跑条件：提供另一个授权隔离本地版本，复用同一合成查询与类型样本；不得连接未授权外部服务。

## 交付与后续

- 代码、测试、报告和证据均留本地；未推送、未部署、未创建 PR。
- `.build-night30/opstool-amd64.exe` 与 `.build-night30/opstool-386.exe` 是本地未跟踪构建产物，不属于任何检查点的纯净提交内容。
- 60 项均已完成，无未执行任务，因此不写 `RESUME.md`。
- 后续仅需 Codex 联审；C44 第二版本按上述条件补验，不阻塞其余 59 项收件。
