# G34-01 · INTEGRATION
- 改动文件：`cmd/opstool/ui_v34_modules_api_flow.go`（新增，ownership 内）、两个 `ui_v34_modules_api_*_test.go`。
- 未改共享入口（interaction/app/窗口过程）、未复制 Core 代码；消费 `apicfg.Store` 现有接口。
- 跨线：真实前台输入需独占桌面；UIA provider 节点扩展属 Codex 共享入口，未越权。
- 下一包 G34-02 从本包 end 继续。
