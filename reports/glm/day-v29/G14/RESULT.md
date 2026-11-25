# G14 · SFTP 目录分页/刷新/归属 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G14-run.log

## 结论

同路径竞争三段

定向回归：`TestNV30G3SamePathCompetition`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G3SamePathCompetition' -v` → exit 0。

（检查点前移。）
