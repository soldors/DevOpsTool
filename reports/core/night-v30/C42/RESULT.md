# C42 · 宽表 CSV 界限

Status: PASS
Evidence: BUILD|checks/c42-tests-amd64.log
Evidence: LOCAL|checks/c42-exits.txt

## 验收

新增 10000 行 × 20 列合成宽表：真实导出 10000 数据行、1,887,874 字节，Outcome 与文件字节一致；本轮耗时约 28.38ms，仅作样本不作性能门禁。首行进度闩锁触发取消，立即 canceled、旧目标不变、无 `.part`。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C42' -count=1 -v   # 0
```

环境：Windows amd64、Go 1.26.1；临时目录、合成快照。生产代码未改。
