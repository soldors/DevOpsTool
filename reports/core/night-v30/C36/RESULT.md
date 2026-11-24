# C36 · 数字误判语料

Status: PASS
Evidence: BUILD|checks/c36-tests-amd64.log
Evidence: LOCAL|checks/c36-exits.txt

## 验收

复跑 C4 与既有精确数值夹具，覆盖不合法小数点、十六进制、NaN/Inf、空串及严格十进制混排。可解析值按精确数值排序，非法文本按 UTF-8 字节序置后；双方可解析时等值/范围与比较一致。

## 命令与退出码

```text
go test ./internal/core/result -run '^(TestNight30C4|TestC1ExactNumeric)' -count=1 -v   # 0
```

环境：Windows amd64、Go 1.26.1；合成数据。生产代码未改。
