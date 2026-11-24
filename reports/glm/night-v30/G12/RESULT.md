# G12 · 多终端输入和输出归属 · RESULT

Status: PASS

Evidence: INJECT|checks/G12-run.log

## 结论

中文名文件/零字节下载 + 断连/取消/成功终态

定向回归：`TestNV30G8ZeroByteAndUnicodeDownload`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G8ZeroByteAndUnicodeDownload' -v` → exit 0。

（检查点前移。）
