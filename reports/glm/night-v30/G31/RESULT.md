# G31 · SFTP 零字节结果 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G31-run.log

## 结论

零字节 + 中文文件名下载终态/字节/收尾

定向回归：`TestNV30G8ZeroByteAndUnicodeDownload`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G8ZeroByteAndUnicodeDownload' -v` → exit 0。

（检查点前移。）
