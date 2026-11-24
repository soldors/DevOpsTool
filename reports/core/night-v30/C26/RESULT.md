# C26 · CSV 路径错误与保旧

Status: PASS
Evidence: BUILD|checks/c26-tests-amd64.log
Evidence: LOCAL|checks/c26-exits.txt

## 验收

新增目标是 `.csv` 目录、父路径是普通文件两类入口，均返回 ErrStorage 且无临时残留；既有 Rename 注入测试继续验证旧目标字节、失败终态和立即重试。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C26' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1；临时路径。生产代码未改。
