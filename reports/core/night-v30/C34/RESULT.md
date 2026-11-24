# C34 · 文本筛选

Status: PASS
Evidence: BUILD|checks/c34-tests-amd64.log
Evidence: LOCAL|checks/c34-exits.txt

## 验收

新增文本筛选用例：Contains 大小写不敏感，中文与补充平面 `😀` 可匹配；Eq 不做前后空白裁剪；空串只匹配显式空串，NULL 只响应 IsNull，Contains 空值不匹配 NULL。原始行序保留。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestNight30C34' -count=1 -v   # 0
```

环境：Windows amd64、Go 1.26.1；合成快照。生产代码未改。
