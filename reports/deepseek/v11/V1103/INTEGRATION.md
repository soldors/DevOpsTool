# V1103 · INTEGRATION（UIA 动作、焦点与读屏实验）

## 包起止与范围

- start：`v11-V1103-start`=`b4c4748`；end：`v11-V1103-end`
- 本包无新增生产源码（复用 v10 provider + v7/v8/v9 动作/焦点逻辑）；证据 `reports/deepseek/v11/V1103/`。

## 动作路由（复用现有 dispatch，不直触后台）

- 导航：`act("module",…,int(m))` → `dispatch`；Run：`act("run")`；Stop：`act("stop")`（见 interaction/ops，Codex）。
- UIA Invoke 应经 `a11yInvokeAction(name)`→`act`→`postToUI`/`dispatch` 回 UI 线程；按 C++ 参考实现 IRawElementProviderSimple/Invoke pattern（Codex 接线），默认关、GDI 回退。

## 焦点/模态

- 模态焦点陷阱：`TestD53*`（ESC 回焦、Tab 范围、变更指纹）；`moveFocus` Tab 链；`focusAfterPaint` 关闭弹窗/详情回焦。
- 焦点链探针：`-keyboardprobe` 六模块 0 空白标签。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestD53|TestD51FocusAnchor|TestV903|TestV1007' -v
go run ./cmd/opstool -render gdi -keyboardprobe
# 外部客户端 Invoke：接线后 UIAutomationClient 调用 InvokePattern
```

## 待实机 / 待裁决

- 外部 UIA Invoke/Stop/焦点/Inspect/Narrator：Go provider 子树+pattern 交 Codex 按参考接线后复验（PARTIAL）。
