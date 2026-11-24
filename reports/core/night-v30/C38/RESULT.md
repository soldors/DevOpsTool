# C38 · 注释空选区

Status: PASS
Evidence: BUILD|checks/c38-tests-amd64.log
Evidence: LOCAL|checks/c38-exits.txt

## 验收

新增注释选区用例：空白、仅注释、未闭合注释脚本不产生语句；选区仅注释时按既有规则回退到 `selStart` 光标并取后续语句；SQL 后未闭合注释保留当前片段，尾随分号按既有 trim 规则移除。

## 命令与退出码

```text
go test ./internal/core/sqltext -run '^TestNight30C38' -count=1 -v   # 0
```

环境：Windows amd64、Go 1.26.1；合成脚本。生产代码未改。
