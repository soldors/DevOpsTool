# G26 · API 草稿耐久与取消保存 · RESULT

Status: PASS

Evidence: LOCAL|checks/G26-run.log

## 结论

双请求独立落盘 + 冷重开回读

定向回归：`TestNV25G2TwoRequestDiskDigest`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G2TwoRequestDiskDigest' -v` → exit 0。

（检查点前移。）

（检查点同步。）

（检查点同步：Evidence 层级修正。）
