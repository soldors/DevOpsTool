# G32 · 特殊文件名归属 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G32-run.log

## 结论

中文+零字节 + 目录收尾

定向回归：`TestNV30G8ZeroByteAndUnicodeDownload`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G8ZeroByteAndUnicodeDownload' -v` → exit 0。

（检查点前移。）
