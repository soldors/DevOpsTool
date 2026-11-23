# V1207 · INTEGRATION（原型还原、Win7 窗口与重绘缺陷收口）

## 包起止与范围

- start：`v12-V1207-start`=`aeccc15`；end：`v12-V1207-end`
- 无新增生产源码（窗口/原型/摘要沿用 v7-v11 交付，经真实截图/测试/探针复核）；证据 `reports/deepseek/v12/V1207/`。

## 关键接口/锚点（沿用）

- 窗口：`initialWindowRect`（居中+物理上限）、`hitTestClient`/`topBarControls`（标题空白拖动 vs 控件命中）、`onDpiChanged`（单次换算）。
- 锚点（逻辑）：顶栏46/会话40/工具行32(共享48)/侧栏268·208/状态28/行高34/详情320/圆角6·8。
- 构建：`scripts\build.ps1` + `-Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe`。

## 复验命令

```powershell
go build ./...; go vet ./...; go test ./...
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -smoke -render gdi; go run ./cmd/opstool -smoke -render d2d
scripts\build.ps1 ; scripts\build.ps1 -Win7 -GoExe 'D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe'
```

## 待实机

- Win7 SP1、Win10 独立、真实 125%/150%、RDP、跨屏/负坐标。
