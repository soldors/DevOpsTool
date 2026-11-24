# D9 · 异 DPI、RDP 与 Narrator · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D9-screens.txt
Evidence: INJECT|checks/D9-geometry.log

## 结论

- **真实双屏（本机两屏均 96 DPI）**：`DISPLAY1` 0,0 1707×1067(primary) / `DISPLAY2` 2560,-87 1920×1080；窗口实际 MoveWindow 到第二屏 `2660,-37` 1000×720，读回一致（跨屏放置成立）。两屏均 96 DPI（**无不同 DPI**）；启动居中/负坐标/DPI 比例 INJECT PASS。
- **异 DPI 跨屏 / RDP 重连 / Narrator 读屏**不在当前环境（同 DPI 双屏、无 RDP、无读屏前台）→ 三项各自 **PARTIAL**。程序化 UIA 注解（D2 枚举名称/状态/焦点）可作读屏数据基础。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；双屏均 96 DPI；无 RDP；桌面共用、无读屏前台。

## 已验

- LOCAL `checks/D9-screens.txt`：双屏 + 移到第二屏 (2660,-37) 1000×720。
- INJECT `checks/D9-geometry.log`（3 PASS）：负坐标居中、DPI 比例。

## 分层（各自）

- 异 DPI：缺（同 96 DPI）；同 DPI 多屏=已验。
- RDP：缺（无会话）。
- 读屏：缺（无 Narrator 前台）。

## 缺什么 / 补测

- ①不同缩放显示器（150%）跨屏记 WM_DPICHANGED 前后命中/编辑器/候选框；②RDP 登录→重连→命中/焦点；③Narrator 导航/执行停止/焦点播报，对照程序化注解。各自单列。

## 参考（R07/UI 规范）

- 单次缩放换 DPI；UIA provider 供读屏。实际采用点：既有 `layout` DPI 换算 + UIA provider。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v   # 0，3 PASS
# 双屏放置：MoveWindow(2660,-37,1000,720)
```

## 源码改动

- 无产品源码改动。证据 2 日志。
