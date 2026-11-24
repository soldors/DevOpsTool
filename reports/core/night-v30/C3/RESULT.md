# C3 · 时间与非法值总序

Status: PASS
Evidence: BUILD|checks/c3-tests-amd64.log
Evidence: BUILD|checks/c3-tests-386.log
Evidence: BUILD|checks/c3-stress-amd64.log
Evidence: LOCAL|checks/c3-exits.txt

## 验收

新增 `internal/core/result/night30_compare_test.go` 的 C3 用例，复用 `view_test.go` 的 `buildSnapshot/col` 夹具；生产代码未改。

- NULL 最前；可解析时间按实际时刻排序；空串与非法文本在可解析时间之后按 UTF-8 字节序排列。
- 正反序、同instant稳定顺序、反对称与传递性逐对/逐三元验证。
- 上下界筛选与比较总序一致；筛选保留快照原序。
- 无时区文本由 `view.go:579` 的 `time.Parse` 按 UTC 解释；带偏移文本按偏移归一为实际时刻。
- 非法时间等值仍为大小写不敏感文本匹配。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C3' -count=1 -v       # amd64: 0
GOARCH=386 go test ./internal/core/result -run '^TestNight30C3' -count=1 -v # 0
go test ./internal/core/result -run '^TestNight30C3' -count=50 -cpu=1,2,4 # 0
```

环境：Windows、Go 1.26.1、amd64/386、`CGO_ENABLED=0`；仅合成内存快照。
