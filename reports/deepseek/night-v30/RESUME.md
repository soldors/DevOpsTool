# night-v30 DeepSeek · RESUME

## 最后已验证提交
- 工作树 `D:\Codes\DevOpsTool\.cache\night-v30\deepseek-ui` · 分支 `night-v30-deepseek`。
- 起点 `e6ab5bb`（产品基线 `f210da4`）。
- **最后已验证 HEAD：`de6c9e0`**（D16 提交；工作树干净；ROUND-1 于 bf0127c）。
- 第一轮门禁：`go test ./... -count=1`=ok、`go vet ./...`=0、x64/x86 `go build ./...`=0；30 项 check-follow-up 全 READY。

## 已完成（31 项，全部 READY）\n- 主 D1–D15：全 PASS（D1 焦点夹紧修复、D10 负坐标布局修复）。\n- 主 D16：PASS（紧凑布局可见焦点）。
- 候补 D31–D45：D44 PARTIAL（截图归属驱动实证，实拍待专用桌面），其余 PASS。

## 下一未完成任务
第二轮：**主 D16–D30**（紧凑布局焦点 / 关闭重开多会话 / IME 隔离 / 原生另存为回焦 / UIA 外部坐标 / UIA 双实例 / UIA provider 关闭期 / 运行取消页状态 / 历史匿名样本 / 历史宽表顺序真库 / RDP多屏几何 / 多编辑器资源 / 原型像素校准 / 四候选运行证据 / 第二轮用户路径）；**候补 D46–D60**（Win7 首帧 / Win10 / Win11 对照 / 真实 IME / Narrator / 高缩放封顶 / RDP 恢复 / UIA 开关失效 / UIA Bounds 隐藏控件 / CSV 实体保存 / 空错误恢复 / 长宽表资源 / 像素复拍 / 离线候选 / 交接）。
- 结束写 `FINAL.md` 对账 60 编号实际状态 + SHA + 证据 + 待 Codex。

## 剩余工作与可复跑命令
- 每项：实现/验证 → 独立提交 `reports/deepseek/night-v30/<ID>/RESULT.md` + 本项证据 → `pwsh -NoProfile -File D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1 -Queue night-v30 -Agent DeepSeek -Task <ID>`。
- 每 5 项更新文件索引（INDEX-02…）。第二轮末 `go test ./...`、`go vet ./...`、x64/x86 构建 + `ROUND-2.md`。
- 复用夹具：`makeAnchorWindow`、`v22CreateParent`、`newMockService`、`waitExport`、`findMatches`、`visibleRowOrder`、`resultRowHit`、`closeInspector`、`activeAfterRemove`、`cycleTab`、paintprobe/keyboardprobe、`newTheme`；drivers 在 `tasks/night-v30/drivers/deepseek/`。

## 当前环境
- Windows 11 build 26300，x64 构建机，Go 1.26.1，VS2022（/utf-8 接收器）；嵌入式 Scintilla；嵌入式 PG16 回环（OPSTOOL_PG_LIVE=1）。
- 缺：独占授权前台、真实微软拼音、异 DPI 显示器、RDP、Narrator、独立 Win7/Win10 目标机 → 相应项记 PARTIAL，保存实证并切独立任务。

## ownership 要点
- 本线仅改：`cmd/opstool/ui_night30_{sql|shell|a11y}_*`、既有 sql/a11y/paint/chrome/layout/native/ime/font/icons/paint_buffer/chrome 等 `_windows.go`、`internal/editor/editor_windows.go`、`tasks/night-v30/drivers/deepseek/*`。
- `interaction_windows.go` 与公共输入路由、Core（internal/core result/export/sqltext、adapters/postgres）、GLM 模块 → 交 Codex/原线，给最短复现。

