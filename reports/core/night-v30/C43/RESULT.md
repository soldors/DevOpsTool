# C43 · 原子替换后的可读性

Status: PASS
Evidence: INJECT|checks/c43-before-shared-reader.log
Evidence: BUILD|checks/c43-after-replacefile-amd64.log
Evidence: BUILD|checks/c43-after-replacefile-386.log
Evidence: BUILD|checks/c43-export-full.log
Evidence: BUILD|checks/c43-full-tests.log
Evidence: BUILD|checks/c43-full-vet.log
Evidence: BUILD|checks/c43-builds.log
Evidence: BUILD|checks/c43-stress.log
Evidence: LOCAL|checks/c43-followup-exits.txt

## 修复

- `internal/core/export/replace_windows.go:12` 在生产提交路径调用 `ReplaceFileW`；目标不存在时回退 `os.Rename`，其他失败仍返回错误并保旧。
- `internal/core/export/replace_other.go:7` 在非 Windows 保持 `os.Rename`。
- `internal/core/export/export.go:78` 的默认提交函数改为平台实现；测试注入点不变。
- `internal/core/export/night30_csv_stress_test.go:130` 从正常 `StartSync` 入口保持共享读取句柄，验证旧句柄继续读完整旧文件、目标路径立即读完整新文件、无临时残留。

## 验收

- Windows 读取者以 `FILE_SHARE_READ|WRITE|DELETE` 打开目标，替换期间旧句柄仍读到完整旧字节；新打开路径立即读到完整新字节。
- amd64 `-count=100 -cpu=1,2,4`、386 `-count=20 -cpu=1,2,4` 均退出 0。
- 完整 export 包、全量测试、全量 vet、amd64/386 构建及 CPU 1/2/4 取消/提交压力均退出 0。
- 修前 `os.Rename` 的 Access denied 证据保留在 `checks/c43-before-shared-reader.log`；本项不再把该平台边界当作未修复缺项。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C43AtomicReplaceReadability$' -count=100 -cpu=1,2,4 -v # 0
GOARCH=386 go test ./internal/core/export -run '^TestNight30C43AtomicReplaceReadability$' -count=20 -cpu=1,2,4 -v # 0
go test ./internal/core/export -count=1 # 0
go test ./... -count=1 # 0
go vet ./... # 0
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o .build-night30/opstool-amd64.exe ./cmd/opstool # 0
GOOS=windows GOARCH=386 CGO_ENABLED=0 go build -o .build-night30/opstool-386.exe ./cmd/opstool # 0
go test ./internal/core/export -run '^(TestDay27C5|TestNight30C6)' -count=50 -cpu=1,2,4 # 0
```

环境：Windows、Go 1.26.1、amd64/386；临时文件与合成完整字节。构建产物仅留本地 `.build-night30/`。
