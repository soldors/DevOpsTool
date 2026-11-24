# C4 · 时间等值筛选与时间总序

Status: PASS
Evidence: INJECT|checks/c4-before-amd64.log
Evidence: BUILD|checks/c4-after-amd64.log
Evidence: BUILD|checks/c4-package-amd64.log
Evidence: BUILD|checks/c4-package-386.log
Evidence: BUILD|checks/c4-stress-amd64.log
Evidence: BUILD|checks/c4-vet-amd64.log
Evidence: LOCAL|checks/c4-env.txt

## 行为变化

`MatchCell` 的时间 `Eq/Ne` 原样落入文本 `EqualFold`，同一实际时刻只匹配字符串完全相同的表示。修前 `2024-01-01T00:30:00+01:00` 与 `2023-12-31T23:30:00Z` 的 Eq 只命中 UTC 一行，Ne 又错误包含其他时区表示，见 `checks/c4-before-amd64.log`。

现在两侧均可解析为时间时，`Eq/Ne` 使用 `time.Time.Compare` 的实际时刻语义；范围操作继续使用既有时间总序。不可解析文本仍按原字符串大小写不敏感匹配，NULL 判断不变。

## 验证

新增 `internal/core/result/time_equality_test.go`：

- 同一时刻的 UTC、`+01:00`、`+08:00`、`-05:00` 表示；
- `0.1` 与 `0.100000000` 小数秒精度；
- 非法时间 `not-a-time`/`NOT-A-TIME` 保留大小写折叠；
- 时间总序中 NULL 最小、有效时间在前、非法文本按字节序；
- 范围筛选、连续筛选和稳定行序；
- 显式 NULL 只响应 IsNull。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestDay27C4' -count=1 -v   # 修前 amd64: 1
go test ./internal/core/result -run '^TestDay27C4' -count=1 -v   # 修后 amd64: 0
go test ./internal/core/result -count=1 -v   # amd64/386: 0
go test ./internal/core/result -run '^TestDay27C4' -count=100   # 0
go vet ./internal/core/result   # 0
```

环境：Windows、Go 1.26.1；amd64 与 386。

## Codex 联调清单

- 仅改变时间列 Eq/Ne：同一时刻不同偏移量/小数精度现在相等。
- 非法时间文本和 NULL 语义未变；前台无需改接口。
