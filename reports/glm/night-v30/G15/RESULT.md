# G15 · 非 SQL 串联 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G15-run.log

## 结论

双目录同名下载归属 + 断连重试

定向回归：`TestNV30G10SameNameAcrossDirs`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G10SameNameAcrossDirs' -v` → exit 0。

（检查点前移。）
