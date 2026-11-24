# D42 · 空白区悬停成本 · RESULT

Status: PASS

Evidence: LOCAL|checks/D42-paintprobe.log

## 结论

- 空白区悬停成本（`-paintprobe` 有效内部 DC，本线所有权）：`blank-cursor-moves=200 paintCount_delta=0`（200 次空白悬停**零额外重绘**）、`gdi-handles 104→105 delta=1`（容差内，无泄漏）、`RESULT=PASS`。
- 结论：非交互区悬停不触发重绘、GDI 句柄稳定——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实内部 DC；默认 GDI。

## 已验（LOCAL，`checks/D42-paintprobe.log`）

- 200 悬停 delta=0、GDI 104→105、RESULT=PASS。

## 参考（R09 绘制成本）

- 参考 R09 空白悬停零重绘；采纳：paintCount 增量与 GDI 监控。

## 命令与退出码

```
go run ./cmd/opstool -render gdi -paintprobe   # 0，RESULT=PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 `checks/D42-paintprobe.log`。
