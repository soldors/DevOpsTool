# D31-01 · Windows 原生外壳、首帧与视觉对齐 · FINAL

轮次 D3101–D3150（50 轮）· 分支 `v31-deepseek` · 起点 `v31-baseline`=`5e55a30b`。

## 状态（50/50：38 PASS / 12 PARTIAL / 0 BLOCKED）
- 客户区与首帧 D3101–D3110：PASS（锚点/初始居中/紧凑/760可达/负坐标平移不变/详情冷启动/空白悬停/首帧差异）。
- 标题栏与布局 D3111–D3120：D3111–D3115/D3118–D3120 PASS；**D3116/D3117 PARTIAL**（真实双击/拖动需独占前台）。
- 字体、主题与状态 D3121–D3130：全 PASS（含修复 `pickAvailable` 空栈越界 panic；含真实 1440×900 截图）。
- 目标系统与跨屏 D3131–D3140：**全 PARTIAL**（缺 Win7 x64/Win10 目标机、异 DPI 双屏、RDP、独占前台；D3131 复用 Win7 x86 既有记录，D3140 模型/模拟层）。
- 原型差异与交付 D3141–D3150：全 PASS（浅/深/高DPI/无杂状态/主题重建/失败矩形/关键复跑/双架构构建/截图索引/原型差异表）。

## 实际修复
- `cmd/opstool/font_windows.go pickAvailable`：installed 非空且 stack 为空时 `stack[len-1]` 越界 panic → 增加 `len(stack)==0 → "Segoe UI"` 守卫（D3122）。

## 证据
- `checks/`：各 5 轮组 JSON 日志（`go test -json -count=1`，真实 Test 名 run+pass）、paintprobe、partial/目标 md、builds、shotindex、diff 表。
- `shots/`：`D3130-sql-1440x900-96dpi.png`（1440×900，96DPI，amd64，light）。
- `PROGRESS.csv`：50 行（Round,Status,Commit,Layer,Evidence,Test,Observation）。

## 门禁
- `go test -count=1 ./cmd/opstool/`=ok；`go vet ./...`=0；x64/386 `go build ./...`=0。

## 实机缺项（PARTIAL 复跑条件）
- Win7 SP1 x64、Win10、125%/150% 缩放、异 DPI 双屏、RDP 重连、真实双击/拖动：目标机运行候选（哈希见 D31-05）、双异 DPI 屏、授权 RDP、独占前台（PID/HWND/owner/标题确认）。

## 参考（db_ops_studio_ui @8970b93）
- R09 窗口/标题栏：`topBar`/`hitTestClient` 命中分离、最大化无边框；R05 编辑器焦点环；R03 结果区锚点。具体见 `checks/D3150-prototypediff.md`。

## 交接
- 下一包 D31-02（SQL 编辑工作流、查找与真实 IME）以本包 end 为 start。
