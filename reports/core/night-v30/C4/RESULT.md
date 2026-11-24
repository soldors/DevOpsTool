# C4 · 精确数值比较

Status: PASS
Evidence: BUILD|checks/c4-tests-amd64.log
Evidence: BUILD|checks/c4-tests-386.log
Evidence: BUILD|checks/c4-stress-amd64.log
Evidence: LOCAL|checks/c4-exits.txt

## 验收

新增 C4 属性用例，覆盖 `2^53` 相邻大整数、高精度小数、极端正负指数、负零、同值不同写法、NaN/Inf/十六进制/非法小数点/空串。

- 比较总序满足反对称与传递性；可解析十进制统一按数值比较，非法文本按字节序排在可解析值之后。
- 双方可解析时，Eq/Ne/Lt/Le/Gt/Ge 与同一比较结果一致；`1.0 == 1.00`。
- 排序稳定与快照不变由既有回归继续覆盖。
- 基线 `testing.AllocsPerRun(1000)` 对 `0.10000000000000001` 与 `0.1` 的单次比较为 **0 allocs/op**，原始日志见 tests-amd64。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C4' -count=1 -v       # amd64: 0
GOARCH=386 go test ./internal/core/result -run '^TestNight30C4' -count=1 -v # 0
go test ./internal/core/result -run '^TestNight30C4' -count=50 -cpu=1,2,4 # 0
```

环境：Windows、Go 1.26.1、amd64/386、`CGO_ENABLED=0`；仅合成数据。生产代码未改。
