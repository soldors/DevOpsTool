# night-v30 Core · 第二轮交接

Status: PASS
Evidence: BUILD|C60/checks/round2-full-tests.log
Evidence: BUILD|C60/checks/round2-vet.log
Evidence: BUILD|C60/checks/round2-builds.log
Evidence: BUILD|C60/checks/round2-stress.log
Evidence: LOOPBACK|C30/checks/c30-loopback-amd64.log.b64
Evidence: LOCAL|C60/checks/c60-accounting.txt

## 起止与进度

- 分支：`night-v30-core`
- 起点：`d692fb867fa5ff9747cd479bb2a66583894f0e7e`（第一轮交接提交）
- 第二轮验证 HEAD：`0ea850afb78503ce532617fd967a3dc6cd4cdf2e`（C60）
- 六十项索引 HEAD：`bfa51e9e65b1a58a95c6723152caeb5ea27686ab`
- 产品基线：`f210da4acbe800ac356a85655c1d5278d624f053`
- C16–C30、C46–C60 共 30 项全部独立提交并过检：30 PASS。
- 两轮累计：57 PASS、3 PARTIAL、0 BLOCKED；C1–C59 机器复查 59/59 READY，C60 单独过检。
- 下一步：提交 `FINAL.md`，保留本地供 Codex 联审；不推送、不部署。

## 实际改动

- C18 生产修复：`internal/adapters/postgres/adapter.go:194` 将无时区时间格式由毫秒改为可选 9 位小数，保留 PG16 的微秒/纳秒；timestamptz 继续 UTC RFC3339。
- C30 同步既有测试契约：`internal/adapters/postgres/postgres_test.go:192` 期望 `.123456`，保留修前失败证据。
- 新增 PG16 目录名称/分页/列 ordinal、自定义与未知 OID、半小时时区、取消后快照所有权、池关闭重开测试。
- 新增多键稳定排序、筛选后分页、10000×20 数值热点、CSV 编码/投影/公式防护、进度与恢复状态、SQL 声明序列和有界 fuzz 测试。
- 除 C18 外，第二轮没有 result/export/sqltext 生产代码改动；未改共享桌面或其他线路文件。

## 第二轮门禁

```text
go test ./... -count=1 # 0
go vet ./... # 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o .build-night30/opstool-amd64.exe ./cmd/opstool # 0
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -o .build-night30/opstool-386.exe ./cmd/opstool # 0
go test ./internal/core/export -run '^(TestDay27C5|TestNight30C6)' -count=50 -cpu=1,2,4 # 0
OPSTOOL_PG_LIVE=1 OPSTOOL_N30_C15_EVIDENCE_DIR=<repo>/reports/core/night-v30/C30/checks go test -tags live ./internal/adapters/postgres -run '^TestNight30Live$/^C15$' -count=1 -v # 0
```

环境：Windows、Go 1.26.1、amd64/386、隔离 PG16.3。常规全量不含 live 标签。原始日志见 `C60/checks/round2-*` 与 `C30/checks/c30-*`。

补充验收：

- C20：10000×20 纯数值排序约 27.1–27.9ms、3 allocs/op；范围筛选约 2.50–2.66ms、1 alloc/op。
- C28：SQL 有界 fuzz 10s，802,073 次通过。
- C29：amd64/386 同一 CSV 均为 505 行、6587 字节，SHA256 `13e774e9676936a315c491b835a56ad54f54df36168a9ed4436decad48901136`。
- C55：SQL fuzz 793,249 次、数值 fuzz 80,651 次通过。

## 待裁决/缺项

- C43 PARTIAL：Windows 目标读取句柄打开时，即使 `FILE_SHARE_DELETE`，`os.Rename` 仍 Access denied。已保旧、无残留、关闭后替换并即时读到完整新文件；需 Codex 裁决产品是否接受该边界或另定 Windows 文件生命周期方案。
- C44 PARTIAL：只有授权本地 PG16.3，缺第二个 PostgreSQL 大版本对照。
- C45 PARTIAL：amd64/386 构建与 386 live 编译通过；race 因默认 cgo 关闭且本机无 gcc 未运行。
- 三项缺项不阻塞其余 57 项收件；复跑条件与证据见 `FINAL.md`。
- 构建产物仅保留本地 `.build-night30/`，未提交二进制。
