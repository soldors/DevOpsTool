# G33-02 FINAL · API 运行状态、故障恢复与出站保护（v33 线第二包）

日期：2026-11-26　分支：v33-glm　前置：v33-G33-01-end

## 结果

50 行 = 48 PASS + 2 PARTIAL（G3653/G3655），无 BLOCKED。
minimumLayer 的 G3655：以 LOOPBACK 超时态语义覆盖 + LOCAL err 截图（PARTIAL 口径）；
G3675 以 LOCAL 真机审计行核对 PASS。

## LOCAL 真机证据

- G3653/G3655：err 预设诊断态真实窗口截图成功；404/timeout 预设驱动停摆（进程残留
  已清理，复跑条件记录）——语义由 TestD31Timeout/TestD31LoopbackStatuses 覆盖。
- G3675：真实下载两行审计（ssh-session + sftp-download）截图；剪贴板独立读回
  masked 摘要（`审计 … SFTP · sftp-download · 成功 · 11 ms`）。

## 证据组

E1–E10 十组提交（G3651–G3700 每五轮一组，SHA 见 git log）。
出站保护全谱：缺失变量/删引用零出站、认证重定向不跟随、匿名按策略、
TLS 默认校验/降级阻断/重定向循环上限（httpsvc 定向）。

## 已知缺口

G3653/G3655 PARTIAL（驱动停摆口径，语义已由回环测试覆盖）。
