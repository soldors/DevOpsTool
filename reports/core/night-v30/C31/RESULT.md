# C31 · 分类异常可区分

Status: PASS
Evidence: BUILD|checks/c31-tests-amd64.log
Evidence: LOCAL|checks/c31-exits.txt

## 验收

新增 `internal/adapters/postgres/night30_errors_test.go`：canceled/deadline、PG `28P01` 认证、`42501` 权限、`25006` 只读分别映射既有错误类别；合成用户名和密码不出现在对外错误。生产分类代码未改。

## 命令与退出码

```text
go test ./internal/adapters/postgres -run '^TestNight30C31' -count=1 -v   # 0
```

环境：Windows amd64、Go 1.26.1；纯合成错误，无外部连接。
