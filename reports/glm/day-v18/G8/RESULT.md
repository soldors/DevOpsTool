# G8 · SFTP 零字节文件与中文文件名 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G8-run.log

## 结论（真实回环 SFTP）

- **中文文件名** `数据 文件.log`：下载成功、字节一致（"中文内容-day18"）。
- **零字节** `zero.bin`：下载成功、目标 0 字节、终态 succeeded。
- 目录收尾：两个目标目录恰各 1 文件、无临时残留。
- 路径/字节数/终态/失败分类均可由 run.log 观察值复核。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV18G8ZeroByteAndUnicodeDownload' -v` → exit 0。

（检查点前移：独立提交。）
