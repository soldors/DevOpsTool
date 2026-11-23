# V607 · INTEGRATION（原生 UI Automation 小范围验证）

## 包起止与范围

- start：`v6-V607-start` = `ff93e00`；end：`v6-V607-end`
- 文件：新增 `cmd/opstool/ui_v6_a11y_windows.go(+_test)`；`reports/deepseek/v6/V607/`。**默认不激活 COM provider，应用仍走 GDI**；未改共享 `interaction/app/main/hit`。

## 关键接口

- `buildAccessibleTree() accessibleTree`：从当前 app 状态即时构建语义树。
- `accessibleTree.dump() string`、`.find(name)`、`.count()`：客户端探测/测试。
- `a11yElement{Name,Role,Enabled,Selected,Focused,Value,X,Y,W,H,Children}`；`a11yRole`：Tab/Button/Text/Document/Group。

## 需 Codex 接线 / 裁决（真实 UIA 服务端）

1. **启用方式**：建议以**实验开关**（如 `-uia` 或构建标签）挂载 COM `UIAutomationCore` 服务端 provider，默认关闭走 GDI；失败自动回退（本模型即为 provider 的数据源）。
2. **provider 骨架**：根 `IRawElementProviderSimple`（窗口）→ 子 provider 由 `buildAccessibleTree()` 节点映射；`GetPropertyValue` 返回 Name(NAME)、ControlType(Role)、IsEnabled、IsSelected；`Navigate` 按 Children 层级。
3. **Invoke 动作映射**：Tab→既有 `module` 动作；执行→`run`；停止→`stop`。跨线程回 UI 线程用既有 `postToUI`（D362）。
4. **焦点/窗口失效**：UIA Focus 事件与窗口关闭置失效需 provider 生命周期配合（本模型即时构建，天然无陈旧节点）。
5. **敏感/去重**：provider 不得暴露 Scintilla 正文为自绘 Text（用原生 Scintilla provider）；不暴露凭据（树已过滤）。
6. **默认裁决建议**：保持**实验/按需**（默认 GDI 稳定），Win7 SP1 读屏实测后再定是否默认启用（D379）。

## 边界/待验

- 覆盖仅自绘外壳语义；GLM 页逐页 UIA 另定。Win7 SP1 首次启动/客户端枚举、真实读屏、MSAA 评估待实机（PARTIAL D372/D374/D375）。

## 合并复验

```powershell
go build ./...; go vet ./...; go test ./...
go test -run TestV607 -v
go run ./cmd/opstool -smoke -render gdi
```
