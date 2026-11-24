# D7 · 标题栏图标与紧凑布局 · RESULT

Status: PASS

Evidence: INJECT|checks/D7-titlebar-tests.log
Evidence: LOCAL|shots/D7-normal.png
Evidence: LOCAL|shots/D7-compact.png

## 结论

- 常规与紧凑宽度（1440/1280/1100/1024/960）下，`topBarControls` 计算的**主题/设置/最小化/最大化/关闭**图标区域均：
  - 落在顶栏矩形内（`bar.Left ≤ r.Left`、`r.Right ≤ bar.Right`）；
  - 尺寸为正（`Right>Left && Bottom>Top`）；
  - **两两不重叠**（5 图标区互斥）；
  - 右侧控件群左侧仍留有品牌/导航空间（`theme.Left > bar.Left`）。
- 窗口按钮随宽度右对齐、随紧凑化不越界、不裁切（几何断言 PASS）；首启居中（普通/负坐标工作区）由既有 `TestV801CenterOnNormalArea/NegativeCoordArea` 覆盖（本项确认布局有效）。
- 常规/紧凑截图归档，标题栏品牌、导航、图标排布与原型一致。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；96 DPI。

## 已验（INJECT，`checks/D7-titlebar-tests.log`，2 PASS）

- `TestD23TitlebarControlsNormalAndCompact`：5 宽度下 5 图标区在栏内、正尺寸、不重叠、留导航空间。
- `TestD23FirstLaunchCenter`：布局有效（居中依赖既有几何）。

## 已验（LOCAL 截图）

- `shots/D7-normal.png`(1280×800)、`shots/D7-compact.png`(1024×680)——仅本应用测试窗口。

## 真实前台（拖动/双击）

- 拖动空白区移动、双击标题最大化/还原的真实前台状态需独占授权前台；本项以几何/命中与离屏截图覆盖，未做真实前台拖动（PARTIAL 单列该前台项；几何验收 PASS）。

## 参考（原型/UI 规范）

- 按用户 HTML 原型与 UI 规范的标题栏间距/图标范围核对；采纳：窗口按钮 43px、选项 28px、右对齐排布。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD23TitlebarControlsNormalAndCompact|TestD23FirstLaunchCenter' -v   # 0，2 PASS
night_capture.ps1（normal/compact）   # 2 图
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_v23_shell_titlebar_windows_test.go`（2 用例）。证据 2 日志 + 2 图。
