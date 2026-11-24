# D3 · 紧凑 SQL 工作区与详情焦点 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D3-compact-focus-tests.log
Evidence: LOCAL|shots/D3-1000-compact.png
Evidence: LOCAL|shots/D3-760-compact.png
Evidence: LOCAL|shots/D3-1000-dark.png

## 结论

- 紧凑 SQL 工作区（两栏浅色 + 深色主题、详情抽屉）在 **1000×720、760×600、1000×720 深色+详情** 三组原生截图下确认：会话/执行目标/分栏/结果区/执行详情抽屉布局正确，长文本省略（省略号可见），运行/停止/导出按钮可操作，无控件遮挡/错位。紧凑布局与 DPI 比例、模态焦点陷阱、Esc 回焦、浅深对比度以 INJECT 验证 PASS。
- **真实前台 Tab 进入各控件 → 打开/关闭详情 → 回焦序列** 的实机走查需独占授权前台；本机与 GLM 共用、未取得独占授权，故该前台焦点序列 **PARTIAL**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；DPI≈150%（96 逻辑截图）。无独占授权前台。

## 已验（分层）

1. INJECT（`checks/D3-compact-focus-tests.log`，6 PASS）：`TestD54CompactLayoutAt1024x768`（紧凑布局）、`TestD54WindowLimitsClampToWorkArea`（上限夹取）、`TestD54EditorRectProportionalAcrossDpi`（DPI 比例）、`TestD53ModalFocusScopeTrapsTab`（模态焦点陷阱）、`TestD53EscapeRejectsHostKeyAndReturnsFocus`（Esc 回焦）、`TestD55FocusContrastBothThemes`（浅深焦点对比度）。
2. LOCAL（原生截图，按用户 HTML 浅色两栏 + 深色）：
   - `shots/D3-1000-compact.png`（1000×720 浅色紧凑）：两栏、会话页签、执行目标 chip、结果/消息/历史页签、导出按钮。
   - `shots/D3-760-compact.png`（760×600 更窄）：列被省略（省略号），运行/停止工具行仍可见可操作，无越界。
   - `shots/D3-1000-dark.png`（1000×720 深色 + `-inspector` 详情抽屉）：右侧「执行详情」抽屉显示 最近一次查询 126行/48ms 成功、连接名称 orders-prod、驱动 PostgreSQL、权限 **只读**、查询超时 30s、结果预览上限 10000、以及生产环境提示；详情可关闭（×）。长连接名/列名以省略号处理。

## 保留 / DevTools 适配（R09）

- 参考 DevTools R09。
- 本项落点：`cmd/opstool/layout_windows.go`（body 分栏 + `l.inspector` 右侧抽屉；`d.app.inspector` 开关）、`paint_inspector_windows.go paintInspector/inspectorTitle`、`interaction_windows.go`（inspector 开合 308/622/658/676、Esc 回焦）、`d53*` 焦点陷阱与 `d55` 对比度。紧凑省略按控件宽度触发，未见遮挡/错位/盲区需修缺陷。

## 预期 vs 实际

- 预期：≥2 客户区宽度 + 浅深主题走会话/执行目标/分栏/结果/消息/详情，长名省略，运行/停止可操作；同尺寸原生截图 + 控件几何 + Tab/关闭详情回焦序列。
- 实际：三组同尺寸截图 + 紧凑/DPI/焦点/对比度测试已取得；**真实前台 Tab/关闭详情回焦序列未取得**（缺独占前台）。

## 失败条件 / 缺什么

- 缺：一段**独占授权前台**，用于真实 Tab 遍历会话/执行目标/分栏/结果/详情、打开与关闭详情、并记录关闭后焦点回落到结果区/编辑器的实际序列。

## 补测步骤

1. 独占前台启动 1000×720（浅色）与 760×600（浅色）与 1000×720（深色 + `-inspector`）。
2. Tab 依次经过 会话页签→执行目标 chip→分栏抓点→结果页签→详情；记录每次 `GetFocus`。
3. 打开详情→关闭详情（× / Esc）→ 记录焦点回落到结果区（再 Tab 回编辑器）。
4. 长中文连接名/列名触发省略，确认运行/停止仍可点；截图同尺寸前后。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD54CompactLayoutAt1024x768|TestD54WindowLimitsClampToWorkArea|TestD54EditorRectProportionalAcrossDpi|TestD53ModalFocusScopeTrapsTab|TestD53EscapeRejectsHostKeyAndReturnsFocus|TestD55FocusContrastBothThemes' -v   # exit 0，6 PASS
night_capture.ps1（1000/760 浅色、1000 深色 -inspector）   # exit 0，三图归档
```

## 源码改动

- 无产品源码改动（紧凑布局与详情抽屉按既有实现符合原型，无遮挡/错位缺陷需修）。
