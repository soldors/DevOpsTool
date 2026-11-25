# D3596 · 全量测试 / vet / 双架构构建 / 定向探针
见 checks/D3596-gates.log 与 D3596-full-json.log：
- `go test ./... -count=1`：tests_pass=1444，fail=0，skips=10（skip 均为环境门控：无 OPSTOOL_PG_*、无 UIA 实验开关等）。
- x64 `go build ./...`=0；386 `go build ./...`=0；`go vet ./...`=0。
- 候选 paintprobe `RESULT=PASS`（delta=0，GDI 104→103）；keyboardprobe 六模块 OK。
