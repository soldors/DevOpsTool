# D31-01 续跑

从 D3121 继续字体、主题与状态。本组台账到 D3120。D3116/D3117 需要独占前台，补验步骤在各自的 checks 记录。

本组证据提交为 884a6cbd551dd080bad77161652fc58a38724fde，上一检查点为 a9aae106。本文件所在的台账提交及它的父提交可用 git log -2 --oneline 核对。

从仓库根运行 pwsh -NoProfile -File tasks/long-run-v31/status.ps1 -Package D31-01 -RequireCheckpoint。从 DeepSeek 工作树运行 go test -json -count=1 ./cmd/opstool -run '^(TestV31FindCaretAfterMinimizeRestore|TestV31LongLabelsAcrossModuleSwitch|TestV31TopBarIconPixelBounds)$' 复跑本组回归。
