# G14 · SFTP 目录分页迟到回投 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G14-run.log

## 结论

同路径竞争三段：拒绝保护 / 独占占用失败 / 解锁重试

定向回归：`TestNV30G3SamePathCompetition`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G3SamePathCompetition' -v` → exit 0。

（检查点前移。）
