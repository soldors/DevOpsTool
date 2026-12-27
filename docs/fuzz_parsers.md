# 高风险解析与导出边界 Fuzz 测试与最小复现语料

本文档列出解析器与导出边界防护的 Fuzz 目标、可直接运行的 `go test -fuzz` 命令，以及仓库内置的最小复现语料说明。全部测试仅使用 Go 标准库与仓库既有依赖（`golang.org/x/text/encoding/simplifiedchinese` 等已在 `go.mod` 中），**零新增依赖**，兼容 `CGO_ENABLED=0`。

## 1. Fuzz 目标一览

| Fuzz 函数 | 包路径 | 覆盖入口 | 测试文件 |
| --- | --- | --- | --- |
| `FuzzParseRingBuffer` | `internal/adapters/tracer` | `ParseRingBuffer`（流式 XEvent XML、内嵌死锁/阻塞 XML） | `internal/adapters/tracer/fuzz_parser_test.go` |
| `FuzzParseMSSQLSpExecutesql` | `internal/adapters/tracer` | `ParseMSSQLSpExecutesql` 与 `FormatMSSQLWithParams` | `internal/adapters/tracer/fuzz_parser_test.go` |
| `FuzzXMLPathLookup` | `cmd/opstool` | `xmlPathLookup`（简化 XPath 取值与深度/节点上限） | `cmd/opstool/fuzz_xml_sftp_path_windows_test.go` |
| `FuzzResponseEncodingDecode` | `internal/core/httpsvc` | `contentTypeCharset`、`xmlDeclaredCharset`、`decodeResponsePreview`（UTF-8/GBK/GB18030） | `internal/core/httpsvc/charset_fuzz_test.go` |
| `FuzzScrubAPIPreviewJSON` | `internal/core/httpsvc` | `scrubAPIPreview`（JSON 预览秘密脱敏与转义秘密） | `internal/core/httpsvc/charset_fuzz_test.go` |
| `FuzzSFTPPathSanitize` | `internal/adapters/ssh` | `validateSFTPName`、`dangerousRemotePath`、`SafeTreeName` | `internal/adapters/ssh/sftp_path_fuzz_test.go` |
| `FuzzSFTPParentPathClean` | `cmd/opstool` | `sftpParentPath`（路径规范化与 `..` 上溯） | `cmd/opstool/fuzz_xml_sftp_path_windows_test.go` |
| `FuzzCSVExportFields` | `internal/core/export` | `writeCSVHeader`、`writeCSVRow`、`writeCSVField`、`formulaGuard` | `internal/core/export/csv_fuzz_test.go` |
| `FuzzRedactURLForHistory` | `internal/core/apicfg` | `RedactURLForHistory`（历史落盘 URL 脱敏） | `internal/core/apicfg/redact_fuzz_test.go` |
| `FuzzSnapshotURLAndSecretRedaction` | `internal/core/workspace` | `SanitizeURLTemplate` 与 `Snapshot`（白名单占位脱敏） | `internal/core/workspace/snapshot_fuzz_test.go` |
| `FuzzSnapshotMalformedAPIFile` | `internal/core/workspace` | `Snapshot` 对畸形/截断 `api.json` 的处理 | `internal/core/workspace/snapshot_fuzz_test.go` |

## 2. 直接可运行的 `go test -fuzz` 命令

注意 Go 工具链的两条规则：
1. 单次 `go test` 的 `-fuzz` 正则**只能匹配一个 Fuzz 函数**（匹配多个会直接报错退出）；要串行跑多个请循环调用（见下方 PowerShell 一键脚本）。
2. 加 `-run='^$'`（或 `-run='^Fuzz目标名$'`）跳过包内其它普通单元测试，直接进入目标 Fuzz；目标自身的 `f.Add` 种子和 `testdata/fuzz` 语料仍会被自动收集执行。

PowerShell（Windows）：

```powershell
$env:CGO_ENABLED = '0'

# 单个目标示例（-fuzztime 可按需改为 30s、2m 等）
go test -run='^$' -fuzz='^FuzzParseRingBuffer$' -fuzztime=30s ./internal/adapters/tracer
go test -run='^$' -fuzz='^FuzzParseMSSQLSpExecutesql$' -fuzztime=30s ./internal/adapters/tracer
go test -run='^$' -fuzz='^FuzzXMLPathLookup$' -fuzztime=30s ./cmd/opstool
go test -run='^$' -fuzz='^FuzzSFTPParentPathClean$' -fuzztime=30s ./cmd/opstool
go test -run='^$' -fuzz='^FuzzResponseEncodingDecode$' -fuzztime=30s ./internal/core/httpsvc
go test -run='^$' -fuzz='^FuzzScrubAPIPreviewJSON$' -fuzztime=30s ./internal/core/httpsvc
go test -run='^$' -fuzz='^FuzzSFTPPathSanitize$' -fuzztime=30s ./internal/adapters/ssh
go test -run='^$' -fuzz='^FuzzCSVExportFields$' -fuzztime=30s ./internal/core/export
go test -run='^$' -fuzz='^FuzzRedactURLForHistory$' -fuzztime=30s ./internal/core/apicfg
go test -run='^$' -fuzz='^FuzzSnapshotURLAndSecretRedaction$' -fuzztime=30s ./internal/core/workspace
go test -run='^$' -fuzz='^FuzzSnapshotMalformedAPIFile$' -fuzztime=30s ./internal/core/workspace

# 一键串行跑完全部 11 个目标（每个 15 秒烟测）
$jobs = @(
    @{ pkg='./internal/adapters/tracer'; name='FuzzParseRingBuffer' },
    @{ pkg='./internal/adapters/tracer'; name='FuzzParseMSSQLSpExecutesql' },
    @{ pkg='./cmd/opstool'; name='FuzzXMLPathLookup' },
    @{ pkg='./cmd/opstool'; name='FuzzSFTPParentPathClean' },
    @{ pkg='./internal/core/httpsvc'; name='FuzzResponseEncodingDecode' },
    @{ pkg='./internal/core/httpsvc'; name='FuzzScrubAPIPreviewJSON' },
    @{ pkg='./internal/adapters/ssh'; name='FuzzSFTPPathSanitize' },
    @{ pkg='./internal/core/export'; name='FuzzCSVExportFields' },
    @{ pkg='./internal/core/apicfg'; name='FuzzRedactURLForHistory' },
    @{ pkg='./internal/core/workspace'; name='FuzzSnapshotURLAndSecretRedaction' },
    @{ pkg='./internal/core/workspace'; name='FuzzSnapshotMalformedAPIFile' }
)
foreach ($j in $jobs) {
    go test -run='^$' -fuzz="^$($j.name)`$" -fuzztime=15s -parallel=4 $j.pkg
    if ($LASTEXITCODE -ne 0) { throw "fuzz failed: $($j.name)" }
}
```

Linux/macOS（bash，仅跨平台内部包）：把 `go test` 前缀改为 `CGO_ENABLED=0 go test` 即可。`cmd/opstool` 目标仅在 Windows 构建。

不带 `-fuzz` 的普通 `go test`（如 `go test -count=1 ./internal/...`）会自动执行全部 `f.Add` 种子和 `testdata/fuzz` 目录下的语料文件（回归模式），同时执行同名文件里的确定性边界回归测试（`TestParseRingBufferMalformedBounds`、`TestMSSQLSpExecutesqlMalformedBounds`、`TestCSVFormulaGuardAndRoundTripEdges` 等）。

## 3. 最小复现语料说明

### 3.1 语料文件格式与存放位置

Go 原生语料文件放在对应包的 `testdata/fuzz/<Fuzz函数名>/<语料名>`，文本格式如下：

```
go test fuzz v1
string("<RingBufferTarget><event name='attention'\x00")
```

- 第一行固定 `go test fuzz v1`。
- 后续每行一个参数，类型须与 `Fuzz...` 回调参数顺序和类型完全一致，支持 `string("...")`、`[]byte("...")`、`uint32(...)` 等 Go 字面量；引号内使用 Go `strconv.Unquote` 转义规则，`\x00` 表示 NUL 字节、`\xff` 表示非法 UTF-8 字节，保证语料为纯 ASCII 文本可入库、可读 diff。

### 3.2 真实 Fuzz 发现的最小崩溃语料（已内置为回归种子）

文件：`internal/core/httpsvc/testdata/fuzz/FuzzResponseEncodingDecode/9ed0f9dd6bd663c8`

```
go test fuzz v1
string("\x8cChArset=")
[]byte("0")
```

- 含义：`Content-Type` 为 9 字节 `"\x8cChArset="`（首字节 `\x8c` 是非法 UTF-8，后跟大写混合 `ChArset=`）。
- 原缺陷：`contentTypeCharset` 在 `lower := strings.ToLower(contentType)` 上找到 `"charset="` 的下标 `i`，却去切原始 `contentType[i+8:]`。`strings.ToLower` 会把非法字节 `\x8c` 替换为 **3 字节** `U+FFFD`，使 `lower` 比原串长 2 字节（`lower` 长度 11，原串长度 9），得到 `i=3` 后在原串切 `[11:]` 触发 `slice bounds out of range [11:9]` panic。
- 修复：在同一字符串 `lower` 上按 `i+len("charset=")` 切片，索引空间严格一致且 charset 只含 ASCII。
- 单独重跑验证：

```powershell
go test -v -run='FuzzResponseEncodingDecode/9ed0f9dd6bd663c8' ./internal/core/httpsvc
```

### 3.3 仓库内置的手工最小复现种子一览

| 语料文件（相对包目录 `testdata/fuzz/...`） | 覆盖的畸形/攻击边界 |
| --- | --- |
| `FuzzParseRingBuffer/truncated-ring-nul` | 截断 `<RingBufferTarget><event` 标签中嵌入 NUL 字节（`\x00`） |
| `FuzzParseRingBuffer/invalid-utf8-event` | 事件 `<value>` 内含 `0xff 0xfe` 非法 UTF-8 字节流 |
| `FuzzParseMSSQLSpExecutesql/unclosed-quote-nul` | `EXEC sp_executesql` 未闭合 `N'...'` 单引号串中嵌入 NUL 与 `--` 注释 |
| `FuzzParseMSSQLSpExecutesql/comment-breakout-attempt` | 参数值 `N'*/ DROP TABLE t --'` 试图逃逸数值注释/引号上下文 |
| `FuzzResponseEncodingDecode/gb18030-truncated-seq` | `charset=GBK` 下 4 字节 GB18030 序列被截断（`81 30 81`） |
| `FuzzCSVExportFields/formula-injection-prefixes` | 公式注入前缀 `=1+1`、Tab+`@`、非数值 `-cmd|' /C calc'!A0` |
| `FuzzCSVExportFields/nul-crlf-quotes-invalid-utf8` | NUL、CRLF 与引号混合、非法 UTF-8 字节与空字符串列 |
| `FuzzSFTPPathSanitize/dotdot-traversal` | 路径穿越 `../..`（应被目录名/安全树名校验拒绝） |
| `FuzzSFTPPathSanitize/nul-byte-in-path` | 路径中嵌入 NUL 字节 `/srv/dir\x00evil`（拒绝 NUL 截断风险） |
| `FuzzRedactURLForHistory/password-contains-at` | URL 密码中包含 `@`（`p@ss:word`）的历史脱敏退化路径 |
| `FuzzSnapshotURLAndSecretRedaction/pass-at-quote` | 快照 URL 密码同时含 `@` 与双引号及查询秘密值 |
| `FuzzXMLPathLookup/xml-deeper-than-128` | 嵌套 200 层（超过 128 层深度上限）的 XML 与 `//a` 路径 |
| `FuzzXMLPathLookup/nul-and-overflow-index` | XML 末尾尾随 NUL 与超出 `int` 容量的索引 `Item[999999999999999999999]` |
| `FuzzSFTPParentPathClean/dotdot-backslash-nul` | 混合正反斜杠 `..\..\srv` + NUL + `/..` 上级目录规范化 |

### 3.4 新增 Fuzz 复现语料的流程

1. Fuzz 发现 panic/不变量违背时，Go 会自动将最小化后的输入写入对应包的 `testdata/fuzz/<Fuzz名>/<哈希>`，并打印：
   `go test -run=<Fuzz名>/<哈希> <包路径>` 复现命令。
2. 该目录下的文件会自动进入版本库候选与普通 `go test` 回归语料；若外部 `$GOCACHE/fuzz/<包>` 缓存中还有新的 interesting 输入，只有 `testdata/fuzz` 下的文件会随仓库分发。
3. 本次审计已把 fuzz 过程中产生的临时误报语料清理，仅保留真实缺陷复现种子（如 3.2）与上表中的手工最小种子，普通 `go test` 下全部通过。
