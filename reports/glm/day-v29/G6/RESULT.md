# G6 · API 请求身份与草稿变更 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G6-run.log

## 结论

同集合两条请求独立落盘 + 冷重开回读 ID/URL 一致

定向回归：`TestNV25G2TwoRequestDiskDigest`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G2TwoRequestDiskDigest' -v` → exit 0。

（检查点前移。）
