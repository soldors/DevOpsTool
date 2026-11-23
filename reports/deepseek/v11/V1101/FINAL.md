# V1101 · 原生 UIA 子树与实际控件几何 · FINAL（D1211–D1260）

## 摘要

- 工作树 `…\long-run-v11\deepseek-ui`，分支 `v11-deepseek`；起始 `v11-V1101-start`=`db6949a`（源基线 `4376732`）。
- 结论：50 轮，PASS 30 / PARTIAL 20 / BLOCKED 0。环境：Win11 内核 26300，桌面未锁屏，外部 UIA 客户端（PowerShell `UIAutomationClient`）可用。

## 关键结论（按裁决 decision-v1101.md 的分阶段口径）

- **v10 窗口根 provider 可被外部跨进程 UIA 客户端读取**（`AutomationElement.FromHandle` → `Name="OpsTool 工作台"`, `ControlType=Window`；子节点为原生 Scintilla Pane）——LOCAL 真实验证，相关轮次 PASS。
- **OpsTool Go 自绘虚拟子片段（Fragment/FragmentRoot）跨进程遍历/Invoke 尚未打通**——按用户裁决标 PARTIAL，并保留跨进程验收目标。上游 C++ 参考 `uia-hwnd-reference` 已在 x64/x86 跨进程枚举到 HWND=0 虚拟 Button（`checks/D1211-D1215-reference-proof.md`），证明平台方案可行。
- 参考修正关键常量：`ProviderOptions_ServerSideProvider=0x2`、`UseComThreading=0x20`；Simple/Fragment/FragmentRoot 为三个独立 IUnknown 接口。OpsTool 早前实验用的 options=3(含 ClientSide) 与合并单 vtable 方式不匹配该模型，故 Go 子树仍待按参考模型另接（交 Codex / 后续会话）。

## 本线实现（已提交、可测）

- `cmd/opstool/ui_v11_a11y_children_windows.go(+_test)`：子树**数据层**——`exposedChildrenData()`（导航 Tab/执行/停止/只读文字白名单）、`runtimeIDForChild`（根哨兵 42+语义 path，稳定）、`exposedChildScreenRect`（客户区→屏幕单次换算）、`childControlType`；4 个 `TestV1101*` PASS。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0/0/0 | 通过（0 FAIL） |
| `go test -run TestV1101` | 0 | 4 PASS |
| `-paintprobe` | 0 | PASS（gdi-handles 104→103） |
| `-keyboardprobe` / `-smoke gdi` | 0/0 | PASS |
| `-uia-probe` | 0 | available=true |

## 证据与十组 SHA

`checks/D1211-D1215.md`(参考proof/tests)、`D1216-D1220.md`…`D1256-D1260.md`、`D1257-*` 探针日志。
十组 SHA：`ac902f1` `321e553` `987eea7` `2a8ab23` `355e777` `68ad367` `2b7b6a9` `9367e77` `a724b4f` `0db7c9a`。

## 待验（PARTIAL / 复现，合计 20 项见 CSV）

- **OpsTool Go 虚拟子片段跨进程遍历/Invoke/RuntimeID/Bounds/焦点**（D1222/1223/1225/1226/1227/1228/1229/1232/1234/1237/1239/1240/1243/1245/1247/1248/1251/1252/1254/1256）——**PARTIAL**：需按 C++ 参考的三接口(Simple/Fragment/FragmentRoot 独立 IUnknown、ProviderOptions=0x2)模型重接 Go provider（交 Codex 平台侧或专门会话），再由外部客户端复验。
- 负坐标多屏（D1240）：无第二显示器。
