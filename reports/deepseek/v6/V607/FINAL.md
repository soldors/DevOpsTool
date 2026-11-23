# V607 · 原生 UI Automation 小范围验证 · FINAL（D351–D380）

## 摘要

- 工作树：`…\long-run-v6\deepseek-ui`，分支 `v6-deepseek`
- 起始：`v6-V607-start` = `ff93e00`（= V605-end）
- 结论：30 轮，PASS 28 / PARTIAL 2（D372 Win7 首次启动、D374 真实读屏）/ BLOCKED 0。

## 主要实现（可独立测试的最小原型）

- `ui_v6_a11y_windows.go`：从当前 UI 状态投影**可访问元素树** `accessibleTree`（名称/角色/启用/选中/焦点/边界/非敏感 Value），覆盖最小范围——顶栏 6 个模块 Tab（活动 Selected）、SQL 执行/停止（状态与实际一致）、生产环境/只读连接/执行目标文字。Scintilla 编辑器以 `Document` 节点表示且**不嵌入正文**（避免与原生子树重复播报）。`dump()` 作为本机 UIA **客户端探测**（D352/D360）。
- **安全启用方式**：默认不激活任何 COM `UIAutomationCore` provider——应用恒走原生 GDI 路径；该模型是可隔离的实验接口，真实 UIA 服务端需 Codex 在 Win7 兼容验证后按需对接，可随时回退 GDI（D356/D376/D379）。
- 未暴露敏感：树不含 password/secret/token/cred（D367）；不重复 Scintilla 正文（D368）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV607` | 0 | 6 项 PASS（含客户端 dump） |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-smoke -render d2d` | 0/0 | PASS |
| `GOARCH=amd64/386 go build` | 0/0 | x64 sha=622CF5..3F832A，x86 sha=4577B2..D2BC2D |

## 客户端探测证据

`shots/D360-a11ytree.log`（dump）：
```
OpsTool 工作台 (Group)
  模块导航 (Group)
    SQL 工作台 (Tab) [selected] ...
  查询操作 (Group)
    执行查询 (Button)
    停止 (Button) [disabled]
  生产环境 (Text) = orders-prod
  只读连接 (Text)
```

## 覆盖清单 / 待验

- **本原型覆盖**：自绘外壳语义（导航/执行/停止/生产只读文字）。**不在原型**：Scintilla 正文（原生子树自有）、资产/API/SSH 等 GLM 页（未纳入本线原型，逐页 UIA 另定）。
- **PARTIAL D372**：Win7 SP1 首次启动与客户端枚举——环境缺失，待 Win7 实机。
- **PARTIAL D374**：真实读屏导航/状态/焦点回落——无读屏环境，待实机。
- **MSAA（D375）**：若目标读屏器不消费 UIA，再评估 MSAA 兼容；本模型为语义子集可映射。
- 区分：dump=UIA 客户端模拟；`-keyboardprobe`=操作路径；**真正读屏**=待实机（D378）。
