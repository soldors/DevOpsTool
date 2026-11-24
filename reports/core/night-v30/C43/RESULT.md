# C43 · 原子替换后的可读性

Status: PARTIAL
Evidence: INJECT|checks/c43-before-shared-reader.log
Evidence: BUILD|checks/c43-tests-amd64.log
Evidence: LOCAL|checks/c43-exits.txt

## 已验证

独立 Windows 读取者以 `FILE_SHARE_DELETE` 打开目标，读到的始终是完整旧文件；读取者关闭后立即 Rename 成功，随后即时读取为完整新文件，无临时残留。CPU 1/2/4 各重复通过。

## 平台缺项

即使读取者显式共享删除，Windows `os.Rename` 在目标句柄仍打开时稳定返回 `Access denied`。原始失败见 before 日志，最终测试记录该平台约束后验证保旧与关闭后重试。不能宣称“读取句柄打开期间替换成功”。

待 Codex/桌面联调：导出时调用方不应长期持有目标句柄；若产品要求替换与持有句柄的读取并发，需另行裁决 Windows `ReplaceFileW`/文件生命周期方案。Core 未为未经裁决的平台语义改生产代码。

## 命令与退出码

```text
go test ./internal/core/export -run '^TestNight30C43' -count=20 -cpu=1,2,4 -v   # 0（平台约束断言）
```

环境：Windows amd64、Go 1.26.1；临时文件、合成完整字节。
