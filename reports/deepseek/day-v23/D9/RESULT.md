# D9 · 跨 DPI、RDP 与读屏 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D9-screens.txt
Evidence: INJECT|checks/D9-geometry.log

## 结论

- **真实双屏（本机两屏均 96 DPI）**：`DISPLAY1` 0,0 1707×1067(primary) / `DISPLAY2` 2560,-87 1920×1080；窗口实际 MoveWindow 到第二屏 `2660,-37`、1000×720，`GetWindowRect` 回读一致（跨屏放置成立）。两屏 DPI 均 96（**无不同 DPI**）。
- 启动居中（普通/负坐标）、DPI 比例 INJECT PASS（3 项）。
- **异 DPI 跨屏 / RDP 重连 / 真实读屏（Narrator）**不在当前环境（双屏同 DPI、无 RDP、无读屏前台）→ 三项各自 **PARTIAL**；同 DPI 多屏真实放置 + 几何已覆盖。程序化 UIA 注解（名称/状态/焦点）见 D4 枚举与 day-v21 D8，可作读屏数据基础。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；双屏均 96 DPI；无 RDP；桌面共用、无读屏前台。

## 已验

- LOCAL `checks/D9-screens.txt`：双屏列表 + 移到第二屏 (2660,-37) 1000×720。
- INJECT `checks/D9-geometry.log`（3 PASS）：负坐标居中、DPI 比例。

## 分层（各自列）

- 异 DPI：缺（本机同 96 DPI）；同 DPI 多屏=已验。
- RDP：缺（无会话）。
- 读屏：缺（无 Narrator 前台）；程序化注解可作数据基础。

## 参考（DevTools R07 / UI 规范）

- 跨 DPI 按 UI 规范单次缩放；读屏复用 UIA provider。实际采用点：既有 `layout` DPI 换算 + UIA provider。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v   # 0，3 PASS
# 双屏放置：MoveWindow(2660,-37,1000,720)
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 2 日志。
