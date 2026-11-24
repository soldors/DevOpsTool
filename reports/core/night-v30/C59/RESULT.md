# C59 · 复跑耗时测量

Status: PASS
Evidence: BUILD|checks/c59-result-amd64.log
Evidence: BUILD|checks/c59-export-amd64.log
Evidence: BUILD|checks/c59-sqltext-amd64.log
Evidence: BUILD|checks/c59-export-386.log

## 验收

固定合成夹具在 Windows amd64 以 `-count=3` 非缓存复跑 result（C4/C21/C37）、export（C29/C50/C58）、sqltext（C27/C28/C56）三段；另在 386 以 `-count=3` 复跑 C29 摘要。四段退出码均 0，单次耗时分别记录在原始 `-v` 日志，不混用为性能门禁。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C(4|21|37)$' -count=3 -v # 0
go test ./internal/core/export -run '^TestNight30C(29|50|58)$' -count=3 -v # 0
go test ./internal/core/sqltext -run '^TestNight30C(27|28|56)$' -count=3 -v # 0
GOARCH=386 go test ./internal/core/export -run '^TestNight30C29$' -count=3 -v # 0
```

环境：Windows、Go 1.26.1、amd64/386；复用本轮夹具。
