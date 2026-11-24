# C37 · 指数极值

Status: PASS
Evidence: BUILD|checks/c37-tests-amd64.log
Evidence: LOCAL|checks/c37-exits.txt

## 验收

新增 1000 位正负指数用例，验证巨大正数、巨大负数、极小正负数、零和同数量级数码差；正反序无溢出。`1eN` 与 `10e(N-1)` 等价，极端指数零与 `-0` 等值。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C37' -count=1 -v   # 0
```

环境：Windows amd64、Go 1.26.1；合成字符串。生产代码未改。
