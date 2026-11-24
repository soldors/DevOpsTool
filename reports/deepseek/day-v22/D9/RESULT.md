# D9 · 异 DPI/RDP 与读屏复核 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D9-screens.txt
Evidence: INJECT|checks/D9-geometry.log

## 结论

- **真实多显示器（本机两块物理屏，均 96 DPI）**：`DISPLAY1` 0,0 1707×1067（primary）/`DISPLAY2` 2560,-87 1920×1080；把窗口实际 MoveWindow 到第二屏 `2660,-37`、1000×720，`GetWindowRect` 回读一致（跨屏放置成立）。`GetDpiForMonitor` 两屏均 96 DPI（**无不同 DPI**）。
- 启动居中（普通/负坐标工作区）、DPI 比例 INJECT PASS（`TestV801CenterInNormalArea/TestV801CenterInNegativeCoordArea/TestD54EditorRectProportionalAcrossDpi`）。
- **真实"不同 DPI"跨屏拖动、RDP 重连恢复、Narrator 读屏**不在当前环境（双屏同 DPI、无 RDP、无读屏前台）→ 三项各自 **PARTIAL**，已完成同 DPI 多屏真实放置与几何覆盖。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；双屏均 96 DPI；无 RDP；桌面共用、无读屏前台。

## 已验

- LOCAL `checks/D9-screens.txt`：双屏 96 DPI，窗口移到第二屏 (2660,-37) 1000×720。
- INJECT `checks/D9-geometry.log`（3 PASS）：负坐标居中、DPI 比例。

## 分层（异 DPI / RDP / 读屏各自）

- 异 DPI：**缺**（本机双屏同 96 DPI）；同 DPI 多屏放置=已验。
- RDP：**缺**（无 RDP 会话）。
- 读屏：**缺**（无 Narrator 前台；程序化 UIA 注解见 day-v21 D8，可作数据基础）。

## 保留 / 引用前序 + 本轮新增

- 复用前序跨屏/DPI 几何与 day-v21 D8 程序化注解。**本轮新增**：day-v22 基线双屏同 DPI 真实放置 + per-monitor DPI 实测 96。

## 缺什么 / 补测

- ①不同缩放显示器（150%）拖窗记 WM_DPICHANGED 前后窗口矩形/命中/Scintilla 子窗；②RDP 登录→拖窗/最大化/还原→断开→重连记首帧/还原/焦点；③Narrator 播报执行/停止名称、焦点、状态，对照程序化注解。三者各自单列。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea|TestD54EditorRectProportionalAcrossDpi' -v   # 0，3 PASS
# 双屏放置：MoveWindow(2660,-37,1000,720)；GetDpiForMonitor=96（两屏）
```

## 源码改动（本线所有权）

- 无产品源码改动。证据：`checks/D9-screens.txt`、`checks/D9-geometry.log`。
