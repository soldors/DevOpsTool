# DeepSeek v32 · RESUME

## 最后一已验证检查点
- 工作树 `D:\Codes\DevOpsTool\.cache\long-run-v32\deepseek-ui` · 分支 `v32-deepseek` · 基线标签 `v32-deepseek-baseline` = `1ca823b1`。
- **D32-01/D32-02 已完成；D32-03 进行中 5/50**：`-Package D32-01 -RequireComplete` = `READY_WITH_GAPS 50/50 PASS=46 PARTIAL=4 BLOCKED=0`。
- 最近两个 SHA：
  - `51c7ec1f` = 分支 HEAD（D3451–D3455 台账提交）。
  - `e148b881` = D3451–D3455 证据组提交（D32-03 start 标签 `8fcf7bab`）。
- 工作树干净。

## 下一轮
- **D3401**（D32-02 首轮：SQL 编辑、查找与真实 IME 的旧证据换算段），从 `51c7ec1f` 继续。
- 之后 D32-03（D3451–）、D32-04（D3501–）、D32-05（D3551–）。

## 本轮已交付（D32-01）
- 50 行台账（46 PASS / 4 PARTIAL）；`reports/deepseek/v32/D32-01/{FINAL.md,INTEGRATION.md,checks/,shots/}`。
- 产品改动 2 处（均在所有权内）：
  1. `topbar_menu_windows.go setNativeTheme` 主题切换释放图标位图缓存；
  2. `chrome_windows.go paintFrame` 去掉 2d550349 的跨帧读取（修复 `-paintprobe` delta=1 回归）。
- 交 Codex 的发现：`theme_windows.go` 深色 `PrimaryText`/`Accent` 对比度 2.27（未改，附建议 diff）。
- 新增测试：`cmd/opstool/ui_v32_shell_{frame,editor,titlebar2,font,icons,failure,repaint,contrast}_windows_test.go`。

## 环境缺项（PARTIAL）
- D3369/D3370（实体双击/拖动，需独占前台）、D3392（深色主按钮对比，交 Codex）、D3394（TARGET 独立目标机/异 DPI 双屏）。

## 复跑命令
```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/long-run-v32/status.ps1" -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32" -Package D32-01 -RequireComplete
go test ./cmd/opstool/ -run 'TestV32' -json -count=1
go build -o dist/v32-x64.exe ./cmd/opstool; ./dist/v32-x64.exe -render gdi -paintprobe
```

## 关键做法（避免重复踩坑）
- 每组 5 行必须在**同一组提交**内引用同一 SHA，且组首行提交需包含该组所有被引用证据文件；同一 `(路径, Test)` 每包只能用一次 → 每轮用独立证据文件或不同 Test 名。
- `status.ps1` 会扫描包内**全部提交**的所有权；修改所有权外文件（如 `theme_windows.go`）会使包校验失败，必须回退并在报告中登记发现。
- CSV 观察字段不能含英文逗号（用中文标点），否则字段数错。
- 真实窗口探针：按 PID + 类名 `OpsToolWorkbench` 过滤可见窗口再取 GetWindowRect（否则拿到 0 尺寸辅助窗）。
- `paintFrame` 测试需 `paintHover = &d.windowHover` 并用 `acquireDC(0)`，否则空指针 panic。
- `paintLiveCatalog` 只有 `d.live != nil` 时由侧栏调用；测试可直接调用它来验证目录失败重试行注册。


