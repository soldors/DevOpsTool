# DeepSeek v32 · RESUME

## 最后一已验证检查点
- 工作树 `D:\Codes\DevOpsTool\.cache\long-run-v32\deepseek-ui` · 分支 `v32-deepseek` · 基线 `v32-deepseek-baseline` = `1ca823b1`。
- **D32-01 / D32-02 / D32-03 已完成**：
  - D32-01 `READY_WITH_GAPS 50/50 PASS=46 PARTIAL=4`，end `a587a79e`
  - D32-02 `READY_WITH_GAPS 50/50 PASS=42 PARTIAL=8`，end `8fcf7bab`
  - D32-03 `READY_WITH_GAPS 50/50 PASS=42 PARTIAL=8`，end `c2417c97`
- 最近 SHA：`884a39e4` = 分支 HEAD（D32-03 收尾补提交）；`c2417c97` = D32-03 end = D32-04 start。
- 工作树干净。

## 下一轮
- **D3501**（D32-04 首轮：实验 UIA、外部客户端与窗口资源），从 `884a39e4` 继续。
- 之后 D32-05（D3551–D3600）。

## 已交付要点
- 产品改动 2 处（D32-01，均在所有权内）：主题切换释放图标位图缓存；改写 2d550349 查找焦点保持以修复 paintprobe 回归。
- 交 Codex 发现 1 项：`theme_windows.go` 深色 PrimaryText/Accent 对比 2.27（附建议 diff）。
- 测试：`cmd/opstool/ui_v32_{shell,sql,a11y}_*_windows_test.go`；全套 `TestV32` 99/99 pass；build/vet=0；paintprobe PASS。

## 环境缺项（PARTIAL 共 20 项）
- 独占前台：实体双击/拖动、真实微软拼音、实体键、真实剪贴板、原生另存为四路径、对话框归属。
- 目标机/异 DPI：D32-01 D3394；D32-02 D3430。
- UI 回环：需注入 `OPSTOOL_PG_HOST/PORT/DB/USER/PASS` 后运行 `-tags live ./cmd/opstool -run TestLiveWorkbenchPostgreSQL`。
- 深色主按钮对比：待 Codex 在 `theme_windows.go` 裁决。

## 复跑命令
```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/long-run-v32/status.ps1" -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32"
go test ./cmd/opstool/ -run 'TestV32' -json -count=1
go build -o dist/v32-x64.exe ./cmd/opstool; ./dist/v32-x64.exe -render gdi -paintprobe
```

## 关键做法（避坑）
- 每组 5 行同一证据 SHA；组首行提交需包含该组所有被引用文件；同一 (路径,Test) 每包只用一次 → 每轮独立文件或不同 Test 名。
- `status.ps1` 扫描包内全部提交的 ownership；改所有权外文件（`theme_windows.go`）会使校验失败。
- CSV 观察字段禁止英文逗号；`cellText` 单返回、`cellOriginal` 返回 (值, isNull)。
- paintFrame 测试需 `paintHover = &d.windowHover` 且用 `acquireDC(0)`；paintLiveCatalog 可直接调用以验证目录失败重试命中。
- 真实验证窗口按 PID + 类名 `OpsToolWorkbench` 过滤，避免拿到 0 尺寸辅助窗。
